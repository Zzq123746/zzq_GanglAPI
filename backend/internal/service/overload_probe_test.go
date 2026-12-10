package service

import (
	"context"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"strconv"
	"testing"
	"time"
)

func TestOverloadProbeTransitions(t *testing.T) {
	cases := []struct {
		from                  string
		failure, pinned, peer bool
		want                  string
	}{
		{"", true, false, true, "pending"},
		{"pending", false, false, false, ""},
		{"pending", true, false, true, "paused"},
		{"pending", true, false, false, "protected"},
		{"protected", true, false, true, "paused"},
		{"paused", false, false, true, "paused"},
		{"paused", true, true, true, "paused"},
		{"paused", false, true, true, "paused"},
		{"new", false, false, false, "new"},
		{"new", false, true, false, ""},
	}
	for _, c := range cases {
		require.Equal(t, c.want, nextOverloadState(c.from, c.failure, c.pinned, c.peer))
	}
	for _, state := range []string{"new", "paused", ""} {
		a := &Account{Status: StatusActive, Schedulable: true, OverloadProbeState: state}
		require.Equal(t, state == "", a.IsSchedulable())
		reset := time.Now().Add(time.Hour)
		a.RateLimitResetAt = &reset
		require.False(t, a.IsSchedulable())
		a.RateLimitResetAt = nil
		a.Schedulable = false
		require.False(t, a.IsSchedulable())
	}
}

func TestOverloadProbeIgnoresUnrelatedErrors(t *testing.T) {
	s := &OverloadProbeService{}
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	for _, err := range []error{context.DeadlineExceeded, errors.New("client disconnected"), &UpstreamFailoverError{StatusCode: 429}, &UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte("maintenance")}} {
		require.False(t, s.ObserveAttempt(context.Background(), a, "gpt-6-sol", time.Now(), nil, err))
	}
}

func TestOverloadProbeRotationSignature(t *testing.T) {
	cfg := &config.Config{}
	cfg.JWT.Secret = "test-gateway-secret"
	s := &OpenAIGatewayService{cfg: cfg}
	stamp := strconv.FormatInt(time.Now().Unix(), 10)
	token := probeRotationToken(cfg.JWT.Secret, "monitor-key", "model", stamp)
	valid := func(token, key, model string) bool {
		return s.WithProbeRotation(context.Background(), token, key, model).Value(rotationContextKey{}) == true
	}
	require.True(t, valid(token, "monitor-key", "model"))
	require.False(t, valid(token, "other-key", "model"))
	require.False(t, valid(token, "monitor-key", "other-model"))
	require.False(t, valid("1", "monitor-key", "model"))
	require.False(t, valid(probeRotationToken(cfg.JWT.Secret, "monitor-key", "model", "1"), "monitor-key", "model"))
}
