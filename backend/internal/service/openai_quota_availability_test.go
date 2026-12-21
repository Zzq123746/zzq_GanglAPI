package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/stretchr/testify/require"
)

func quotaAccount(now time.Time) *Account {
	return &Account{ID: 60, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Extra: map[string]any{
		"codex_usage_updated_at": now.Add(-11 * time.Minute).Format(time.RFC3339),
		"codex_5h_used_percent":  0.0, "codex_5h_reset_at": now.Add(270 * time.Minute).Format(time.RFC3339),
		"codex_7d_used_percent": 100.0, "codex_7d_reset_at": now.Add(72 * time.Hour).Format(time.RFC3339),
	}}
}

func TestOpenAIQuotaAvailability(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	a := quotaAccount(now)
	require.True(t, a.IsRateLimited())
	require.False(t, a.IsSchedulableForModel("gpt-5"))
	require.Nil(t, a.RateLimitResetAt)
	var counts AccountAvailabilityCounts
	counts.Count(a)
	require.Equal(t, AccountAvailabilityCounts{Total: 1, RateLimited: 1}, counts)
	end, reason := a.EffectiveRateLimit(now)
	require.Equal(t, "7d", reason)
	require.Equal(t, now.Add(72*time.Hour), *end)
	a.Extra["codex_5h_used_percent"] = 100.0
	require.True(t, a.isRateLimitedAt(now.Add(5*time.Hour)))
	require.False(t, a.isRateLimitedAt(now.Add(72*time.Hour)))
	a.Extra["codex_7d_used_percent"] = 0.0
	end, reason = a.EffectiveRateLimit(now)
	require.Equal(t, "5h", reason)
	require.Equal(t, now.Add(270*time.Minute), *end)
	a.Extra["codex_5h_used_percent"] = 99.9
	require.True(t, a.IsSchedulable())
	a.Extra["codex_5h_used_percent"] = "100"
	delete(a.Extra, "codex_5h_reset_at")
	a.Extra["codex_5h_reset_after_seconds"] = 720
	require.True(t, a.isRateLimitedAt(now))
	require.False(t, a.isRateLimitedAt(now.Add(time.Minute)))
	a.Platform = PlatformAnthropic
	require.False(t, a.isRateLimitedAt(now))
	a.Platform, a.Type = PlatformOpenAI, AccountTypeAPIKey
	require.False(t, a.isRateLimitedAt(now))
}

func TestOpenAIQuotaIgnoresIncompleteRecovery(t *testing.T) {
	now := time.Now().UTC()
	for _, field := range []string{"", `"used_percent":null,`, `"used_percent":-1,`, `"used_percent":0,`} {
		var w OpenAIRateLimitWindow
		require.NoError(t, json.Unmarshal([]byte(`{`+field+`"limit_window_seconds":604800,"reset_after_seconds":600}`), &w))
		updates := buildOpenAIAutoResetUsageUpdates(&OpenAIQuotaUsage{RateLimit: &OpenAIRateLimit{SecondaryWindow: &w}}, now)
		if field == `"used_percent":0,` {
			require.Equal(t, 0.0, updates["codex_7d_used_percent"])
		} else {
			require.Empty(t, updates)
		}
	}
	h := make(http.Header)
	h.Set("x-codex-primary-used-percent", "0")
	h.Set("x-codex-primary-window-minutes", "10080")
	h.Set("x-codex-primary-reset-after-seconds", "600")
	updates, err := extractOpenAICodexProbeUpdates(&http.Response{StatusCode: http.StatusBadGateway, Header: h})
	require.Error(t, err)
	require.Empty(t, updates)
}

func TestOpenAIQuotaCheckPreservesIndependentRestrictions(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	until := now.Add(3 * time.Hour)
	for name, change := range map[string]func(*Account){
		"manual":     func(a *Account) { a.Schedulable = false },
		"disabled":   func(a *Account) { a.Status = StatusDisabled },
		"error":      func(a *Account) { a.Status = StatusError },
		"paused":     func(a *Account) { a.OverloadProbeState = "paused" },
		"temp":       func(a *Account) { a.TempUnschedulableUntil = &until },
		"overloaded": func(a *Account) { a.OverloadUntil = &until },
		"expired":    func(a *Account) { a.AutoPauseOnExpired = true; a.ExpiresAt = &now },
	} {
		t.Run(name, func(t *testing.T) {
			a := quotaAccount(now)
			change(a)
			require.False(t, needsQuotaCheck(a, now))
			a.Extra["codex_7d_used_percent"] = 0.0
			require.False(t, a.IsSchedulable())
		})
	}
	a := quotaAccount(now)
	limited := now.Add(-time.Hour)
	a.RateLimitedAt = &limited
	a.RateLimitResetAt = &until
	fresh := map[string]any{"codex_7d_used_percent": 0, "codex_7d_reset_at": now.Add(7 * 24 * time.Hour).Format(time.RFC3339)}
	require.False(t, a.QuotaCooldownRecovered(fresh, now))
	until = now.Add(72*time.Hour + time.Second)
	require.True(t, a.QuotaCooldownRecovered(fresh, now))
	require.False(t, a.QuotaCooldownRecovered(fresh, limited))
	require.False(t, a.QuotaCooldownRecovered(map[string]any{"codex_5h_used_percent": 0}, now))
}

type quotaScanRepo struct{ *autoResetTestAccountRepo }

func (r *quotaScanRepo) ListWithFilters(_ context.Context, _ pagination.PaginationParams, _, _, status, _ string, _ int64, _ string) ([]Account, *pagination.PaginationResult, error) {
	if status != "" {
		return nil, nil, errors.New("scan must include exhausted accounts")
	}
	return []Account{*r.account}, nil, nil
}

func TestOpenAIQuotaCheckSkipsCreditDetails(t *testing.T) {
	a := quotaAccount(time.Now())
	a.Credentials = map[string]any{"chatgpt_account_id": "test-workspace"}
	repo := &stubQuotaAccountRepo{accounts: map[int64]*Account{a.ID: a}}
	tokens := &stubQuotaTokenCache{tokens: map[string]string{OpenAITokenCacheKey(a): "test-token"}}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Path != "/backend-api/wham/usage" {
			t.Errorf("unexpected quota request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"rate_limit":{"secondary_window":{"used_percent":1,"limit_window_seconds":604800,"reset_after_seconds":3600}}}`))
	}))
	defer srv.Close()
	quota := NewOpenAIQuotaService(repo, nil, NewOpenAITokenProvider(repo, tokens, nil), newQuotaRedirectingFactory(srv), nil)
	s := NewOpenAIQuotaAutoResetService(repo, quota, nil, nil, nil, nil, nil)
	defer s.Stop()
	require.NoError(t, s.checkExhaustedQuota(withOpenAIAutoResetContext(t.Context()), a.ID))
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, 1.0, repo.extraUpdates[a.ID]["codex_7d_used_percent"])
}

func TestOpenAIQuotaCheckBackground(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	a := quotaAccount(now)
	repo := &quotaScanRepo{&autoResetTestAccountRepo{account: a}}
	q := &autoResetTestQuota{queryErr: context.DeadlineExceeded}
	s := NewOpenAIQuotaAutoResetService(repo, q, nil, nil, nil, nil, nil)
	defer s.Stop()
	s.scanEnabledAccounts(ctx)
	s.scanEnabledAccounts(ctx)
	require.Empty(t, s.queue)
	require.Len(t, s.quotaChecks, 1)
	require.ErrorIs(t, s.checkExhaustedQuota(ctx, <-s.quotaChecks), context.DeadlineExceeded)
	require.False(t, a.IsSchedulable())
	q.queryErr = nil
	q.usage = &OpenAIQuotaUsage{RateLimit: &OpenAIRateLimit{PrimaryWindow: &OpenAIRateLimitWindow{UsedPercent: 0, LimitWindowSeconds: 18000, ResetAfterSeconds: 3600}}}
	require.NoError(t, s.checkExhaustedQuota(ctx, a.ID))
	require.False(t, a.IsSchedulable(), "a partial 5h reading cannot release the 7d window")
	a.Extra["codex_usage_updated_at"] = now.Add(-11 * time.Minute).Format(time.RFC3339)
	q.usage.RateLimit.SecondaryWindow = &OpenAIRateLimitWindow{UsedPercent: 1, LimitWindowSeconds: 604800, ResetAt: now.Add(7 * 24 * time.Hour).Unix()}
	require.NoError(t, s.checkExhaustedQuota(ctx, a.ID))
	require.True(t, a.IsSchedulable())
	require.NoError(t, s.checkExhaustedQuota(ctx, a.ID))
	require.EqualValues(t, 3, q.queryCalls.Load())
	require.Zero(t, q.resetCalls.Load())
}
