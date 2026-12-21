package service

import (
	"context"
	"log/slog"
	"math"
	"time"
)

// OpenAIQuotaLimit reports the last exhausted window to reset. A quota snapshot
// never overwrites the operator switch, the actual 429 or a separate cooldown.
func (a *Account) OpenAIQuotaLimit(now time.Time) (string, time.Time) {
	if a == nil || !a.IsOpenAIOAuth() || len(a.Extra) == 0 {
		return "", time.Time{}
	}
	var last time.Time
	var limiting string
	for _, window := range []string{"5h", "7d"} {
		used := readOpenAIQuotaUsedPercent(a.Extra, window)
		if used < 100 || math.IsNaN(used) || math.IsInf(used, 0) {
			continue
		}
		until, ok := openAICodexWindowResetAt(a.Extra, window)
		if !ok || !until.After(now) {
			continue
		}
		if until.After(last) {
			last, limiting = until, window
		}
	}
	return limiting, last
}

// EffectiveRateLimit returns the display deadline and, when applicable, the
// quota window responsible. A missing reset must not become a sliding timeout.
func (a *Account) EffectiveRateLimit(now time.Time) (*time.Time, string) {
	if a.IsActive() && a.Schedulable && a.OverloadProbeState != "paused" {
		window, end := a.OpenAIQuotaLimit(now)
		if window != "" && (a.RateLimitResetAt == nil || !end.Before(*a.RateLimitResetAt)) {
			return &end, window
		}
	}
	return a.RateLimitResetAt, ""
}

func (a *Account) isRateLimitedAt(now time.Time) bool {
	until, _ := a.EffectiveRateLimit(now)
	return until != nil && now.Before(*until)
}

// QuotaCooldownRecovered only retires a persisted 429 that matches a previously
// exhausted quota window. Other 429 deadlines and all independent gates survive.
func (a *Account) QuotaCooldownRecovered(updates map[string]any, observed time.Time) bool {
	if !a.IsOpenAIOAuth() || a.RateLimitedAt == nil || a.RateLimitResetAt == nil ||
		!observed.After(*a.RateLimitedAt) || !observed.Before(*a.RateLimitResetAt) {
		return false
	}
	for _, window := range []string{"5h", "7d"} {
		old, ok := openAICodexWindowResetAt(a.Extra, window)
		if !ok || readOpenAIQuotaUsedPercent(a.Extra, window) < 100 || old.Sub(*a.RateLimitResetAt).Abs() > 2*time.Second {
			continue
		}
		used, ok := resolveAccountExtraNumber(updates, "codex_"+window+"_used_percent")
		end, known := openAICodexWindowResetAt(updates, window)
		if ok && used >= 0 && used < 100 && known && end.After(observed) {
			return true
		}
	}
	return false
}

func needsQuotaCheck(a *Account, now time.Time) bool {
	if a == nil || !a.IsActive() || !a.Schedulable || a.OverloadProbeState == "paused" ||
		(a.AutoPauseOnExpired && a.ExpiresAt != nil && !now.Before(*a.ExpiresAt)) ||
		(a.OverloadUntil != nil && now.Before(*a.OverloadUntil)) ||
		(a.TempUnschedulableUntil != nil && now.Before(*a.TempUnschedulableUntil)) {
		return false
	}
	window, _ := a.OpenAIQuotaLimit(now)
	return window != "" && openAIAutoResetSnapshotStale(a.Extra, now)
}

// One worker for all exhausted accounts, independent of the reset-credit queue.
func (s *OpenAIQuotaAutoResetService) runQuotaChecks() {
	defer s.wg.Done()
	for {
		select {
		case <-s.ctx.Done():
			return
		case id := <-s.quotaChecks:
			ctx, cancel := context.WithTimeout(withOpenAIAutoResetContext(s.ctx), 30*time.Second)
			err := s.checkExhaustedQuota(ctx, id)
			cancel()
			if err != nil && s.ctx.Err() == nil {
				slog.Warn("openai_quota_check_failed", "account_id", id)
			}
		}
	}
}

func (s *OpenAIQuotaAutoResetService) checkExhaustedQuota(ctx context.Context, id int64) error {
	a, err := s.accountRepo.GetByID(ctx, id)
	now := time.Now()
	if err != nil || !needsQuotaCheck(a, now) {
		return err
	}
	var usage *OpenAIQuotaUsage
	if q, ok := s.quota.(*OpenAIQuotaService); ok {
		usage, err = q.queryUsage(ctx, id, quotaQueryOptions{})
	} else {
		usage, err = s.quota.QueryUsage(ctx, id)
	}
	if err != nil {
		return err
	}
	var updates map[string]any
	if a.IsShadow() {
		updates = buildCodexSparkWindowExtraUpdates(usage, now)
	} else {
		updates = buildOpenAIAutoResetUsageUpdates(usage, now)
	}
	if !hasOpenAIQuotaObservation(updates) {
		return nil
	}
	return s.accountRepo.UpdateExtra(ctx, id, updates)
}
