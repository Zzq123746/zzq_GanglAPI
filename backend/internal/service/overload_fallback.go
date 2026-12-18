package service

import (
	"context"
	"errors"
	"sync/atomic"
)

// Keep protected accounts out of sticky selection, pricing and Top-K until the
// normal scheduler has exhausted the request's eligible alternatives. A wait
// plan is a valid selection. Only repeat a search that actually skipped a
// protected account, preserving the original exclusions and admission checks.
type overloadFallbackKey struct{}

type overloadFallback struct {
	deferred atomic.Bool
}

func (f *overloadFallback) firstPass(ctx context.Context) context.Context {
	return context.WithValue(ctx, overloadFallbackKey{}, f)
}

// A previous_response_id is bound to one upstream credential. Its owner must
// remain eligible even when the owner is a protected fallback account.
func withoutOverloadFallback(ctx context.Context) context.Context {
	return context.WithValue(ctx, overloadFallbackKey{}, (*overloadFallback)(nil))
}

func (f *overloadFallback) retry(err error) bool {
	return err != nil && f.deferred.Load() &&
		(errors.Is(err, ErrNoAvailableAccounts) || errors.Is(err, ErrNoAvailableCompactAccounts))
}

func deferProtectedAccount(ctx context.Context, a *Account) bool {
	if a == nil || a.OverloadProbeState != "protected" || ctx == nil {
		return false
	}
	f, _ := ctx.Value(overloadFallbackKey{}).(*overloadFallback)
	if f == nil {
		return false
	}
	f.deferred.Store(true)
	return true
}
