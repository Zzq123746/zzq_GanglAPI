package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"math"
	"slices"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	MonitorSpeedMaxAge  = 30 * time.Minute
	monitorSpeedSamples = 3
)

var errInvalidSpeedTestInterval = infraerrors.BadRequest("INVALID_SPEED_TEST_INTERVAL", "speed test interval must be 600, 1800, 3600 or 10800 seconds")

func validSpeedTestInterval(seconds int) bool {
	return seconds == 600 || seconds == 1800 || seconds == 3600 || seconds == 10800
}

func defaultSpeedTestInterval(seconds int) int {
	if seconds == 0 {
		return 600
	}
	return seconds
}

func MonitorSpeedIntervalFor(m *ChannelMonitor) time.Duration {
	return time.Duration(defaultSpeedTestInterval(m.SpeedTestIntervalSeconds)) * time.Second
}

// MonitorOutputSpeed contains only aggregate measurement metadata, never text or credentials.
type MonitorOutputSpeed struct {
	TokensPerSecond float64   `json:"tokens_per_second"`
	SampleCount     int       `json:"sample_count"`
	MeasuredAt      time.Time `json:"measured_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type MonitorSpeedSample struct {
	TokensPerSecond float64   `json:"tokens_per_second"`
	OutputTokens    int64     `json:"output_tokens"`
	GenerationMS    int64     `json:"generation_ms"`
	FirstTextMS     int64     `json:"first_text_ms"`
	MeasuredAt      time.Time `json:"measured_at"`
}

type MonitorSpeedRecord struct {
	MonitorID  int64
	Model      string
	ConfigHash string
	Samples    []MonitorSpeedSample
}

// Separate storage means speed requests never contribute to the availability timeline.
type ChannelMonitorSpeedRepository interface {
	ClaimSpeedTest(context.Context, int64, string, string) (bool, error)
	SaveSpeedSample(context.Context, int64, string, string, MonitorSpeedSample) error
	ListSpeedSamples(context.Context, []int64) ([]MonitorSpeedRecord, error)
}

// Compute this before decrypting APIKey. MarkChecked changes UpdatedAt, so using
// UpdatedAt as a configuration version would invalidate speed data every minute.
func MonitorSpeedConfigHash(m *ChannelMonitor) string {
	b, err := json.Marshal([]any{m.Provider, m.APIMode, m.Endpoint, m.APIKey, m.PrimaryModel,
		m.ExtraModels, m.ExtraHeaders, m.BodyOverrideMode, m.BodyOverride, m.CheckMode, m.Enabled, m.SpeedTestEnabled, defaultSpeedTestInterval(m.SpeedTestIntervalSeconds)})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func speedTestEligible(m *ChannelMonitor) bool {
	_, _, supported := providerAdapterFor(m.Provider, m.APIMode)
	return m.Enabled && m.SpeedTestEnabled && supported && validSpeedTestInterval(defaultSpeedTestInterval(m.SpeedTestIntervalSeconds)) && defaultCheckMode(m.CheckMode) != MonitorCheckModeQuota
}

// RunDueSpeedTests runs serially on its own runner loop. Claims survive restarts
// and prevent the same monitor/model from being sampled twice by multiple replicas.
func (s *ChannelMonitorService) RunDueSpeedTests(ctx context.Context) {
	repo, ok := s.repo.(ChannelMonitorSpeedRepository)
	if !ok || !s.probeRuntime(ctx).ActiveProbesAllowed() {
		return
	}
	monitors, err := s.repo.ListEnabled(ctx)
	if err != nil {
		slog.Warn("channel_monitor: load speed monitors failed", "error", err)
		return
	}
	for _, m := range monitors {
		if !speedTestEligible(m) {
			continue
		}
		for _, model := range normalizeModels(append([]string{m.PrimaryModel}, m.ExtraModels...)) {
			if ctx.Err() != nil || !s.probeRuntime(ctx).ActiveProbesAllowed() {
				return
			}
			s.runDueSpeedTest(ctx, repo, m.ID, model)
		}
	}
}

func (s *ChannelMonitorService) runDueSpeedTest(ctx context.Context, repo ChannelMonitorSpeedRepository, id int64, model string) {
	// Reload before each paid request to honor edits, disablement and key rotation.
	m, err := s.repo.GetByID(ctx, id)
	if err != nil || !speedTestEligible(m) || (model != m.PrimaryModel && !slices.Contains(m.ExtraModels, model)) {
		return
	}
	hash := MonitorSpeedConfigHash(m)
	if hash == "" {
		return
	}
	s.decryptInPlace(m)
	if m.APIKeyDecryptFailed || m.APIKey == "" {
		return
	}
	claimed, err := repo.ClaimSpeedTest(ctx, id, model, hash)
	if err != nil || !claimed {
		if err != nil {
			slog.Warn("channel_monitor: claim speed test failed", "monitor_id", id, "error", err)
		}
		return
	}
	probeCtx, cancel := context.WithTimeout(ctx, monitorRequestTimeout)
	defer cancel()
	sample, err := runMonitorSpeedTest(probeCtx, m, model)
	if err != nil {
		// Parser errors contain only fixed diagnostics, never upstream response bodies.
		slog.Info("channel_monitor: speed sample unavailable", "monitor_id", id, "model", model, "reason", err)
		return
	}
	if err := repo.SaveSpeedSample(ctx, id, model, hash, *sample); err != nil {
		slog.Warn("channel_monitor: save speed sample failed", "monitor_id", id, "error", err)
	}
}

func (s *ChannelMonitorService) attachOutputSpeeds(ctx context.Context, monitors []*ChannelMonitor, views []*UserMonitorView) {
	repo, ok := s.repo.(ChannelMonitorSpeedRepository)
	if !ok || !s.probeRuntime(ctx).ActiveProbesAllowed() {
		return
	}
	ids := make([]int64, 0, len(monitors))
	configs := make(map[int64]*ChannelMonitor)
	for _, m := range monitors {
		if speedTestEligible(m) {
			ids = append(ids, m.ID)
			configs[m.ID] = m
		}
	}
	if len(ids) == 0 {
		return
	}
	records, err := repo.ListSpeedSamples(ctx, ids)
	if err != nil {
		slog.Warn("channel_monitor: load output speeds failed", "error", err)
		return
	}
	speeds := make(map[int64]*MonitorOutputSpeed)
	for _, r := range records {
		if m := configs[r.MonitorID]; m != nil && m.PrimaryModel == r.Model && MonitorSpeedConfigHash(m) == r.ConfigHash {
			speeds[m.ID] = summarizeSpeedSamples(r.Samples, time.Now(), MonitorSpeedIntervalFor(m)*monitorSpeedSamples)
		}
	}
	for _, v := range views {
		v.OutputSpeed = speeds[v.ID]
		v.SpeedTestEnabled = configs[v.ID] != nil
	}
}

func summarizeSpeedSamples(samples []MonitorSpeedSample, now time.Time, maxAge time.Duration) *MonitorOutputSpeed {
	values := make([]float64, 0, monitorSpeedSamples)
	latest := time.Time{}
	for i := len(samples) - 1; i >= 0 && len(values) < monitorSpeedSamples; i-- {
		sample := samples[i]
		if sample.MeasuredAt.After(now) || !sample.MeasuredAt.Add(maxAge).After(now) ||
			sample.OutputTokens < monitorSpeedMinTokens || sample.GenerationMS < monitorSpeedMinDuration.Milliseconds() ||
			sample.TokensPerSecond <= 0 || math.IsNaN(sample.TokensPerSecond) || math.IsInf(sample.TokensPerSecond, 0) {
			continue
		}
		values = append(values, sample.TokensPerSecond)
		if sample.MeasuredAt.After(latest) {
			latest = sample.MeasuredAt
		}
	}
	if len(values) == 0 {
		return nil
	}
	slices.Sort(values)
	median := values[len(values)/2]
	if len(values)%2 == 0 {
		median = (values[len(values)/2-1] + median) / 2
	}
	return &MonitorOutputSpeed{TokensPerSecond: median, SampleCount: len(values), MeasuredAt: latest, ExpiresAt: latest.Add(maxAge)}
}
