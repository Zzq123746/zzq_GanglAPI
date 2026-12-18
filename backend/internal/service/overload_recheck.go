package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// Probe at most one account per tick, sharing the normal scheduled test limit.
func (s *ScheduledTestRunnerService) recheckProtected() {
	select {
	case s.workers <- struct{}{}:
		defer func() { <-s.workers }()
	default:
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := s.probes.RecheckProtected(ctx, s.accountTestSvc); err != nil {
		slog.Warn("protected account recheck failed", "error", err)
	}
}

// RecheckProtected claims a due account across replicas. No locks are held
// during the upstream request. The lease outlives the worker deadline, and the
// claim time fences late results from a different protection window.
func (s *OverloadProbeService) RecheckProtected(ctx context.Context, tester *AccountTestService) error {
	var id int64
	var model string
	var claimed time.Time
	err := s.db.QueryRowContext(ctx, `WITH due AS (
		SELECT id FROM accounts
		WHERE overload_probe_state='protected' AND deleted_at IS NULL
		  AND platform='openai' AND type='oauth' AND parent_account_id IS NULL
		  AND status='active' AND schedulable
		  AND (overload_recheck_at IS NULL OR overload_recheck_at <= now())
		  AND EXISTS (SELECT 1 FROM overload_probe_settings WHERE enabled)
		ORDER BY overload_recheck_at NULLS FIRST, id LIMIT 1 FOR UPDATE SKIP LOCKED
	)
	UPDATE accounts a SET overload_recheck_at=now()+interval '1 minute'
	FROM due WHERE a.id=due.id
	RETURNING a.id,coalesce(a.overload_probe_model,''),now()`).Scan(&id, &model, &claimed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if !overloadProbeAccount(a) || a.OverloadProbeState != "protected" || !a.IsSchedulable() {
		return nil
	}
	model = protectedProbeModel(a, model)
	if model == "" {
		return nil
	}
	var thresholds map[string]int
	if s.settings != nil {
		thresholds = s.settings.GetAccountSchedulingThresholds(ctx)
		ctx = withOpenAIQuotaAutoPauseSettings(ctx, s.settings.GetOpenAIQuotaAutoPauseSettings(ctx))
	}
	if EvaluateAccountSchedulingThreshold(a, thresholds, time.Now()).ShouldPause ||
		!isOpenAICompatibleAccountEligibleForRequest(ctx, a, PlatformOpenAI, model, false, OpenAIEndpointCapabilityResponses) {
		return nil
	}
	available, err := hasOverloadReplacement(ctx, s.db, a, model, thresholds)
	if err != nil || !available {
		return err
	}
	result, err := tester.RunTestBackground(ctx, id, model)
	if err != nil {
		return err
	}
	slog.Info("protected account rechecked", "account_id", id, "model", model, "status", result.Status, "overload", result.overload503)
	if !result.overload503 && result.Status != "success" {
		return nil
	}
	// transition serializes pauses and checks replacement coverage again.
	err = s.transition(ctx, id, model, claimed, result.overload503)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}

func protectedProbeModel(a *Account, model string) string {
	usable := func(m string) bool {
		return m != "" && !isCodexDedicatedMediaModel(m) && a.IsModelSupported(m) &&
			!isCodexDedicatedMediaModel(a.GetMappedModel(m))
	}
	if model = strings.TrimSpace(model); model != "" {
		if usable(model) {
			return model
		}
		return ""
	}
	if usable(openai.DefaultTestModel) {
		return openai.DefaultTestModel
	}
	for _, m := range localCodexFallbackModelIDs(nil, []Account{*a}) {
		if usable(m) {
			return m
		}
	}
	return ""
}
