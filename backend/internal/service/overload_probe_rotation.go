package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"maps"
	"strconv"
	"strings"
	"time"
)

// A monitor may target an external site. Bind the short-lived signature to the
// monitor's own credential and model; never trust a client-provided boolean.
const ProbeRotationHeader = "X-Sub2API-Probe-Rotation"

func probeRotationToken(secret, key, model, stamp string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte("overload-rotation-v1\x00" + stamp + "\x00" + model + "\x00" + key))
	return stamp + "." + hex.EncodeToString(mac.Sum(nil))
}

func (s *OpenAIGatewayService) SetOverloadProbe(probes *OverloadProbeService) {
	s.overloadProbe = probes
}

type rotationContextKey struct{}

func (s *OpenAIGatewayService) WithProbeRotation(ctx context.Context, header, key, model string) context.Context {
	if header == "" || s == nil || s.cfg == nil || s.cfg.JWT.Secret == "" || key == "" {
		return ctx
	}
	stamp, _, ok := strings.Cut(header, ".")
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	age := time.Since(time.Unix(seconds, 0))
	if !ok || err != nil || age < -time.Minute || age > 2*time.Minute || !hmac.Equal([]byte(header), []byte(probeRotationToken(s.cfg.JWT.Secret, key, model, stamp))) {
		return ctx
	}
	return context.WithValue(ctx, rotationContextKey{}, true)
}

func (s *OpenAIGatewayService) rotationExclusions(ctx context.Context, group *int64, model string) (map[int64]struct{}, bool) {
	if s.overloadProbe == nil || group == nil || openAICompositePoolActive(ctx) {
		return nil, false
	}
	id, accounts, err := s.overloadProbe.rotationPreference(ctx, *group, model)
	if err != nil {
		slog.Warn("channel probe rotation failed", "error", err)
	}
	if id == 0 {
		return nil, false
	}
	ids := make(map[int64]struct{}, len(accounts))
	for i := range accounts {
		if accounts[i].ID != id {
			ids[accounts[i].ID] = struct{}{}
		}
	}
	return ids, true
}

func (s *ChannelMonitorService) rotationHeaders(m *ChannelMonitor, model string) map[string]string {
	if s.probeSigningKey == "" || m.Provider != MonitorProviderOpenAI {
		return m.ExtraHeaders
	}
	headers := maps.Clone(m.ExtraHeaders)
	if headers == nil {
		headers = map[string]string{}
	}
	headers[ProbeRotationHeader] = probeRotationToken(s.probeSigningKey, m.APIKey, model, strconv.FormatInt(time.Now().Unix(), 10))
	return headers
}
