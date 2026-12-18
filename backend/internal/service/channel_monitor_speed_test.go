//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func speedEvents(events ...string) string {
	return "data: " + strings.Join(events, "\n\ndata: ") + "\n\n"
}

func TestMonitorSpeedStreamProtocols(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		tokens     int64
	}{
		{"responses", speedEvents(`{"type":"response.created"}`, `{"type":"response.output_item.added","item":{"type":"reasoning"}}`,
			`{"type":"response.output_text.delta","delta":"First half"}`, `{"type":"response.output_text.delta","delta":" second half."}`,
			`{"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":120,"output_tokens_details":{"reasoning_tokens":40}}}}`), 80},
		{"chat", speedEvents(`{"choices":[{"delta":{"role":"assistant"}}]}`, `{"choices":[{"delta":{"content":"First half"}}]}`,
			`{"choices":[{"delta":{"content":" second half."}}]}`, `{"choices":[{"delta":{},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"completion_tokens":80}}`, "[DONE]"), 80},
		{"anthropic", speedEvents(`{"type":"message_start"}`, `{"type":"content_block_delta","delta":{"type":"text_delta","text":"First half"}}`,
			`{"type":"content_block_delta","delta":{"type":"text_delta","text":" second half."}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":80}}`, `{"type":"message_stop"}`), 80},
		{"gemini", speedEvents(`{"candidates":[{"content":{"parts":[{"thought":true,"text":"thinking"}]}}]}`,
			`{"candidates":[{"content":{"parts":[{"text":"First half"}]}}]}`, `{"candidates":[{"content":{"parts":[{"text":" second half."}]}}]}`,
			`{"candidates":[{"finishReason":"STOP"}],"usageMetadata":{"candidatesTokenCount":80,"thoughtsTokenCount":40}}`), 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			now := start
			sample, err := readMonitorSpeedStream(strings.NewReader(": heartbeat\n\n"+tc.body), tc.name, start, func() time.Time { now = now.Add(time.Second); return now })
			require.NoError(t, err)
			require.Equal(t, tc.tokens, sample.OutputTokens)
			require.Equal(t, int64(1000), sample.GenerationMS)
			require.Equal(t, float64(tc.tokens), sample.TokensPerSecond)
			require.GreaterOrEqual(t, sample.FirstTextMS, int64(2000), "metadata/thinking must not start the text clock")
		})
	}
}

func TestMonitorSpeedRejectsInvalidOrMisleadingSamples(t *testing.T) {
	prefix := speedEvents(`{"type":"response.output_text.delta","delta":"a"}`, `{"type":"response.output_text.delta","delta":"b"}`)
	complete := `{"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":80}}}`
	for _, tc := range []struct {
		name, body string
		tick       time.Duration
	}{
		{"sse-failure-despite-http-200", prefix + speedEvents(`{"type":"response.failed","response":{"error":{"message":"secret upstream details"}}}`), time.Second},
		{"truncated", prefix, time.Second},
		{"missing-usage", prefix + speedEvents(`{"type":"response.completed","response":{"status":"completed"}}`), time.Second},
		{"tiny-answer", prefix + speedEvents(strings.Replace(complete, ":80", ":2", 1)), time.Second},
		{"buffered", prefix + speedEvents(complete), time.Microsecond},
		{"reasoning-without-breakdown", speedEvents(`{"type":"response.output_item.added","item":{"type":"reasoning"}}`) + prefix + speedEvents(complete), time.Second},
		{"tool-call", prefix + speedEvents(`{"type":"response.output_item.added","item":{"type":"function_call"}}`, complete), time.Second},
		{"negative-usage", prefix + speedEvents(strings.Replace(complete, ":80", ":-1", 1)), time.Second},
		{"incomplete", prefix + speedEvents(`{"type":"response.incomplete"}`), time.Second},
		{"malformed", prefix + speedEvents("not json"), time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			now := start
			sample, err := readMonitorSpeedStream(strings.NewReader(tc.body), "responses", start, func() time.Time { now = now.Add(tc.tick); return now })
			require.Error(t, err)
			require.Nil(t, sample)
			require.NotContains(t, err.Error(), "secret upstream details")
		})
	}
}

func TestMonitorSpeedSummaryAndConfiguration(t *testing.T) {
	now := time.Now()
	samples := []MonitorSpeedSample{}
	for _, rate := range []float64{20, 80, 40} {
		samples = append(samples, MonitorSpeedSample{TokensPerSecond: rate, OutputTokens: 80, GenerationMS: 1000, MeasuredAt: now.Add(-time.Minute)})
	}
	result := summarizeSpeedSamples(samples, now, MonitorSpeedMaxAge)
	require.Equal(t, 40.0, result.TokensPerSecond)
	require.Equal(t, 3, result.SampleCount)
	require.Nil(t, summarizeSpeedSamples(samples, now.Add(MonitorSpeedMaxAge), MonitorSpeedMaxAge))
	samples[0].MeasuredAt = now.Add(time.Hour)
	require.Equal(t, 60.0, summarizeSpeedSamples(samples, now, MonitorSpeedMaxAge).TokensPerSecond)
	m := &ChannelMonitor{Enabled: true, SpeedTestEnabled: true, Provider: MonitorProviderOpenAI, PrimaryModel: "example", APIKey: "encrypted-a"}
	hash := MonitorSpeedConfigHash(m)
	m.LastCheckedAt = &now
	m.UpdatedAt = now
	require.Equal(t, hash, MonitorSpeedConfigHash(m), "health checks must not invalidate speed samples")
	m.APIKey = "encrypted-b"
	require.NotEqual(t, hash, MonitorSpeedConfigHash(m))
	require.True(t, speedTestEligible(m))
	m.CheckMode = MonitorCheckModeQuota
	require.False(t, speedTestEligible(m))
	for _, seconds := range []int{600, 1800, 3600, 10800} {
		require.True(t, validSpeedTestInterval(seconds))
		m.SpeedTestIntervalSeconds = seconds
		require.Equal(t, time.Duration(seconds)*time.Second, MonitorSpeedIntervalFor(m))
	}
	for _, seconds := range []int{-1, 0, 60, 599, 1200, 10801} {
		require.False(t, validSpeedTestInterval(seconds))
	}
	old := []MonitorSpeedSample{{TokensPerSecond: 40, OutputTokens: 80, GenerationMS: 2000, MeasuredAt: now.Add(-2 * time.Hour)}}
	require.NotNil(t, summarizeSpeedSamples(old, now, 9*time.Hour), "a 3-hour interval must survive until the next scheduled test")
	require.Nil(t, summarizeSpeedSamples(old, now, 30*time.Minute))
}

func TestMonitorSpeedFixedRequestCannotBeOverridden(t *testing.T) {
	m := &ChannelMonitor{Provider: MonitorProviderOpenAI, APIMode: MonitorAPIModeResponses, Endpoint: "https://example.test", APIKey: "test-only-key",
		BodyOverrideMode: MonitorBodyOverrideModeReplace, BodyOverride: map[string]any{"input": "old probe", "stream": false, "max_output_tokens": 999999, "reasoning": map[string]string{"effort": "low"}}}
	url, raw, headers, err := monitorSpeedRequest(m, "test-model")
	require.NoError(t, err)
	require.Equal(t, "https://example.test/v1/responses", url)
	require.Equal(t, "Bearer test-only-key", headers["Authorization"])
	var body map[string]any
	require.NoError(t, json.Unmarshal(raw, &body))
	require.Equal(t, monitorSpeedPrompt, body["input"])
	require.Equal(t, true, body["stream"])
	require.Equal(t, float64(monitorSpeedMaxTokens), body["max_output_tokens"])
	require.Equal(t, map[string]any{"effort": "low"}, body["reasoning"])
	m.Provider = MonitorProviderGemini
	url, _, _, err = monitorSpeedRequest(m, "gemini-example")
	require.NoError(t, err)
	require.Equal(t, "https://example.test/v1beta/models/gemini-example:streamGenerateContent?alt=sse", url)
}

type speedRepoStub struct {
	ChannelMonitorRepository
	monitor *ChannelMonitor
	claimed bool
}

func (r *speedRepoStub) ListEnabled(context.Context) ([]*ChannelMonitor, error) {
	return []*ChannelMonitor{r.monitor}, nil
}
func (r *speedRepoStub) GetByID(context.Context, int64) (*ChannelMonitor, error) {
	return r.monitor, nil
}
func (r *speedRepoStub) ClaimSpeedTest(context.Context, int64, string, string) (bool, error) {
	r.claimed = true
	return false, nil
}
func (r *speedRepoStub) SaveSpeedSample(context.Context, int64, string, string, MonitorSpeedSample) error {
	panic("unexpected write")
}
func (r *speedRepoStub) ListSpeedSamples(context.Context, []int64) ([]MonitorSpeedRecord, error) {
	return nil, nil
}

func TestMonitorSpeedFailsClosedWithoutRuntimeAndOptIn(t *testing.T) {
	repo := &speedRepoStub{monitor: &ChannelMonitor{Enabled: true, SpeedTestEnabled: true, Provider: MonitorProviderOpenAI}}
	svc := NewChannelMonitorService(repo, nil)
	svc.RunDueSpeedTests(context.Background())
	require.False(t, repo.claimed)
	repo.monitor.SpeedTestEnabled = false
	require.False(t, speedTestEligible(repo.monitor))
}

func TestMonitorSpeedHTTPReadsIncrementalTextAndCancels(t *testing.T) {
	swapMonitorHTTPClient(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-only", r.Header.Get("Authorization"))
		require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
		require.Equal(t, "GanglAPI-Channel-Speed/1.0", r.UserAgent())
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.Equal(t, true, body["stream"])
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, speedEvents(`{"type":"response.output_text.delta","delta":"first"}`))
		flusher, ok := w.(http.Flusher)
		require.True(t, ok)
		flusher.Flush()
		timer := time.NewTimer(600 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-r.Context().Done():
			return
		case <-timer.C:
		}
		_, _ = fmt.Fprint(w, speedEvents(`{"type":"response.output_text.delta","delta":"last"}`,
			`{"type":"response.completed","response":{"status":"completed","usage":{"output_tokens":80,"output_tokens_details":{"reasoning_tokens":0}}}}`))
	}))
	defer server.Close()
	m := &ChannelMonitor{Provider: MonitorProviderOpenAI, APIMode: MonitorAPIModeResponses, Endpoint: server.URL, APIKey: "test-only"}
	sample, err := runMonitorSpeedTest(context.Background(), m, "test")
	require.NoError(t, err)
	require.Equal(t, int64(80), sample.OutputTokens)
	require.GreaterOrEqual(t, sample.GenerationMS, int64(500))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = runMonitorSpeedTest(ctx, m, "test")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "test-only")
}
