//go:build integration

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestOverloadProbeAccountLifecycle(t *testing.T) {
	ctx := context.Background()
	s := service.NewOverloadProbeService(integrationDB, nil, nil)
	cfg, err := s.Settings(ctx)
	require.NoError(t, err)
	require.False(t, cfg.Enabled)
	require.Equal(t, 5, cfg.RecoverySuccesses)
	var group int64
	require.NoError(t, integrationDB.QueryRow("INSERT INTO groups(name,platform) VALUES('probe-lifecycle-test','openai') RETURNING id").Scan(&group))
	t.Cleanup(func() { _, _ = integrationDB.Exec("DELETE FROM groups WHERE id=$1", group) })
	create := func() *service.Account {
		a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Status: service.StatusActive, Schedulable: true}
		require.NoError(t, integrationDB.QueryRow("INSERT INTO accounts(name,platform,type) VALUES('probe-test','openai','oauth') RETURNING id,overload_probe_state").Scan(&a.ID, &a.OverloadProbeState))
		t.Cleanup(func() { _, _ = integrationDB.Exec("DELETE FROM accounts WHERE id=$1", a.ID) })
		_, err := integrationDB.Exec("INSERT INTO account_groups(account_id,group_id) VALUES($1,$2)", a.ID, group)
		require.NoError(t, err)
		return a
	}
	a, b := create(), create()
	require.NoError(t, s.Configure(ctx, service.OverloadProbeSettings{Enabled: true, RecoverySuccesses: 5, RecoveryCron: "*/30 * * * *"}))
	t.Cleanup(func() { require.NoError(t, s.Configure(ctx, cfg)) })
	newcomer := create()
	require.Empty(t, newcomer.OverloadProbeState)
	plans := NewScheduledTestPlanRepository(integrationDB)
	due, err := plans.ListDue(ctx, time.Now())
	require.NoError(t, err)
	require.False(t, hasManagedPlan(due, newcomer.ID))
	require.True(t, newcomer.IsSchedulable())
	// Take the newcomer out of the two-peer last-account scenario.
	_, err = integrationDB.Exec("UPDATE accounts SET schedulable=false WHERE id=$1", newcomer.ID)
	require.NoError(t, err)
	fail := &service.UpstreamFailoverError{StatusCode: 503, ResponseBody: []byte(`{"error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}`)}
	report := func(a *service.Account, start time.Time) { s.ObserveAttempt(ctx, a, "gpt-6-sol", start, nil, fail) }
	state := func(a *service.Account) string {
		var v string
		require.NoError(t, integrationDB.QueryRow("SELECT overload_probe_state FROM accounts WHERE id=$1", a.ID).Scan(&v))
		return v
	}
	start := time.Now()
	report(a, start)
	report(a, start)
	require.Equal(t, "pending", state(a))
	report(b, time.Now())
	var wg sync.WaitGroup
	for _, candidate := range []*service.Account{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); report(candidate, time.Now()) }()
	}
	wg.Wait()
	require.ElementsMatch(t, []string{"paused", "protected"}, []string{state(a), state(b)})
	repo := NewAdminAccountRepository(integrationEntClient, integrationDB, nil)
	_, err = integrationDB.Exec("UPDATE accounts SET rate_limit_reset_at=now()+interval '1 hour',schedulable=true WHERE id=$1", newcomer.ID)
	require.NoError(t, err)
	errAccount := create()
	_, err = integrationDB.Exec("UPDATE accounts SET status='error' WHERE id=$1", errAccount.ID)
	require.NoError(t, err)
	disabled := create()
	_, err = integrationDB.Exec("UPDATE accounts SET schedulable=false WHERE id=$1", disabled.ID)
	require.NoError(t, err)
	counts, err := repo.CountAvailability(ctx, "openai", "", "", "", group, "")
	require.NoError(t, err)
	require.Equal(t, service.AccountAvailabilityCounts{Available: 1, Paused503: 1, RateLimited: 1, Errors: 1, Unschedulable: 1, Total: 5}, counts)
	paused := a
	if state(b) == "paused" {
		paused = b
	}
	eligible := b
	if paused.ID == b.ID {
		eligible = a
	}
	for status, expectedID := range map[string]int64{
		"available": eligible.ID, "paused_503": paused.ID, "availability_rate_limited": newcomer.ID, "error": errAccount.ID, "unschedulable": disabled.ID,
	} {
		accounts, page, err := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 1}, "openai", "", status, "", group, "")
		require.NoError(t, err, status)
		require.EqualValues(t, 1, page.Total, status)
		require.Len(t, accounts, 1, status)
		require.Equal(t, expectedID, accounts[0].ID, status)
	}
	_, err = integrationDB.Exec("UPDATE accounts SET schedulable=false WHERE id=$1", paused.ID)
	require.NoError(t, err)
	counts, err = repo.CountAvailability(ctx, "openai", "", "", "", group, "")
	require.NoError(t, err)
	require.Zero(t, counts.Paused503)
	require.Equal(t, 2, counts.Unschedulable)
	for status, want := range map[string]int64{"paused_503": 0, "unschedulable": 2} {
		_, page, err := repo.ListWithFilters(ctx, pagination.PaginationParams{Page: 1, PageSize: 10}, "openai", "", status, "", group, "")
		require.NoError(t, err)
		require.EqualValues(t, want, page.Total)
	}
	_, err = integrationDB.Exec("UPDATE accounts SET schedulable=true WHERE id=$1", paused.ID)
	require.NoError(t, err)
	managed, err := plans.ListByAccountID(ctx, paused.ID)
	require.NoError(t, err)
	require.True(t, hasManagedPlan(managed, paused.ID))
	plan := managed[0]
	require.NotNil(t, plan.ProtectionStartedAt)
	require.NotNil(t, plan.NextRunAt)
	require.Equal(t, 30*time.Minute, plan.NextRunAt.Sub(*plan.ProtectionStartedAt))
	// A late completion skips elapsed slots, keeping this account's original phase.
	var next time.Time
	require.NoError(t, integrationDB.QueryRow(`SELECT overload_next_recovery('*/15 * * * *',$1,NULL,$2,NULL)`, *plan.ProtectionStartedAt, plan.ProtectionStartedAt.Add(37*time.Minute)).Scan(&next))
	require.Equal(t, 45*time.Minute, next.Sub(*plan.ProtectionStartedAt))
	plan.CronExpression = "*/10 * * * *"
	_, err = plans.Update(ctx, plan)
	require.NoError(t, err)
	require.NoError(t, s.Configure(ctx, service.OverloadProbeSettings{Enabled: true, RecoverySuccesses: 3, RecoveryCron: "*/15 * * * *"}))
	plan, err = plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	require.Equal(t, "*/10 * * * *", plan.CronExpression)
	require.Equal(t, 10*time.Minute, plan.NextRunAt.Sub(*plan.ProtectionStartedAt))

	// Claiming a due test must not display the worker lease as the next test.
	_, err = integrationDB.Exec(`UPDATE scheduled_test_plans SET next_run_at=now()-interval '1 second' WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	plan, err = plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	lease := time.Now().Add(6 * time.Minute)
	claimed, err := plans.ClaimDue(ctx, plan.ID, *plan.NextRunAt, lease)
	require.NoError(t, err)
	require.True(t, claimed)
	claimed, err = plans.ClaimDue(ctx, plan.ID, *plan.NextRunAt, lease.Add(time.Second))
	require.NoError(t, err)
	require.False(t, claimed)
	due, err = plans.ListDue(ctx, time.Now())
	require.NoError(t, err)
	require.False(t, hasManagedPlan(due, paused.ID))
	require.NoError(t, plans.UpdateAfterRun(ctx, plan.ID, lease, *plan.NextRunAt, nil, lease))
	plan, err = plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, plan.LastRunAt) // Skipping a limited account is not a test.
	require.Equal(t, 10*time.Minute, plan.NextRunAt.Sub(*plan.ProtectionStartedAt))

	// Use the normal save/prune path, even with just one visible result.
	// Reconstructing the service between runs also exercises persisted progress.
	recordTest := func(start time.Time, status string) {
		scheduled := service.NewScheduledTestService(plans, NewScheduledTestResultRepository(integrationDB))
		result := &service.ScheduledTestResult{Status: status, StartedAt: start, FinishedAt: start}
		require.NoError(t, scheduled.SaveResult(ctx, plan.ID, 1, result))
	}
	for i := 0; i < 2; i++ {
		recordTest(time.Now(), "success")
	}
	require.Equal(t, "paused", state(paused))
	recordTest(time.Now(), "failed")
	recordTest(time.Now(), "success")
	second := time.Now()
	recordTest(second, "success")
	recordTest(second, "success")
	recordTest(start, "success") // result from before this pause
	require.Equal(t, "paused", state(paused))
	_, err = integrationDB.Exec("UPDATE accounts SET schedulable=false,rate_limit_reset_at=now()+interval '1 hour' WHERE id=$1", paused.ID)
	require.NoError(t, err)
	recordTest(time.Now(), "success")
	require.Empty(t, state(paused))
	closed, err := plans.GetByID(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, closed.ProtectionEndedAt)
	require.True(t, closed.ProtectionEndedAt.After(*plan.ProtectionStartedAt))
	require.False(t, closed.ProtectionDisabled)
	require.Nil(t, closed.NextRunAt)
	resultRepo := NewScheduledTestResultRepository(integrationDB)
	rounds, err := resultRepo.ListRecoveryRounds(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, rounds, 1)
	require.Equal(t, closed.ProtectionEndedAt, rounds[0].EndedAt)
	require.Len(t, rounds[0].Results, 1)
	require.Equal(t, 3, *rounds[0].Results[0].RecoveryStreak)
	require.Equal(t, 3, *rounds[0].Results[0].RecoveryTarget)
	var retained int
	require.NoError(t, integrationDB.QueryRow("SELECT count(*) FROM overload_recovery_tests WHERE account_id=$1", paused.ID).Scan(&retained))
	require.Zero(t, retained)
	require.NoError(t, s.Configure(ctx, cfg))
	var manual, limited bool
	require.NoError(t, integrationDB.QueryRow("SELECT schedulable,rate_limit_reset_at>now() FROM accounts WHERE id=$1", paused.ID).Scan(&manual, &limited))
	require.False(t, manual)
	require.True(t, limited)
	require.Empty(t, state(paused))
	require.Empty(t, state(newcomer))

	// A later pause reuses the plan, while the completed round keeps its own results.
	require.NoError(t, s.Configure(ctx, service.OverloadProbeSettings{Enabled: true, RecoverySuccesses: 2, RecoveryCron: "*/15 * * * *"}))
	report(paused, time.Now())
	report(paused, time.Now())
	require.Equal(t, "paused", state(paused))
	rounds, err = resultRepo.ListRecoveryRounds(ctx, plan.ID)
	require.NoError(t, err)
	require.Len(t, rounds, 2)
	require.Empty(t, rounds[0].Results)
	require.Nil(t, rounds[0].EndedAt)
	require.Equal(t, closed.ProtectionEndedAt, rounds[1].EndedAt)
	require.NoError(t, s.Configure(ctx, cfg))
	rounds, err = resultRepo.ListRecoveryRounds(ctx, plan.ID)
	require.NoError(t, err)
	require.True(t, rounds[0].Disabled)
	require.NotNil(t, rounds[0].EndedAt)
}
func TestOverloadProbeUpgradeReleasesWaitingAccounts(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	var id int64
	require.NoError(t, tx.QueryRow(`INSERT INTO accounts(name,platform,type,overload_probe_state) VALUES ('upgrade-waiting','openai','oauth','new') RETURNING id`).Scan(&id))
	_, err = tx.Exec(`INSERT INTO scheduled_test_plans(account_id,overload_managed) VALUES ($1,true), ($1,false)`, id)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("258_gangl_overload_recovery_settings.sql")
	require.NoError(t, err)
	_, err = tx.Exec(string(migration))
	require.NoError(t, err)
	var state string
	var managed, manual int
	require.NoError(t, tx.QueryRow("SELECT overload_probe_state FROM accounts WHERE id=$1", id).Scan(&state))
	require.Empty(t, state)
	require.NoError(t, tx.QueryRow("SELECT count(*) FILTER (WHERE overload_managed), count(*) FILTER (WHERE NOT overload_managed) FROM scheduled_test_plans WHERE account_id=$1", id).Scan(&managed, &manual))
	require.Zero(t, managed)
	require.Equal(t, 1, manual)
}

func hasManagedPlan(plans []*service.ScheduledTestPlan, id int64) bool {
	for _, p := range plans {
		if p.OverloadManaged && p.AccountID == id {
			return true
		}
	}
	return false
}
