//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestScopedPoolMembersPostgresRefresh(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
		CREATE TEMP TABLE accounts(id bigint, platform text, type text, deleted_at timestamptz,
			overload_probe_state text DEFAULT '', auto_pause_on_expired boolean DEFAULT true, extra jsonb DEFAULT '{}',
			status text DEFAULT 'active', schedulable boolean DEFAULT true, expires_at timestamptz,
			rate_limit_reset_at timestamptz, overload_until timestamptz, temp_unschedulable_until timestamptz);
		CREATE TEMP TABLE account_groups(account_id bigint, group_id bigint);
		INSERT INTO accounts (id, platform, type) SELECT id, 'openai', 'oauth' FROM generate_series(1,15) AS id;
		INSERT INTO account_groups SELECT id, 1 FROM accounts WHERE id <> 14;
		INSERT INTO account_groups SELECT id, 2 FROM accounts WHERE id <> 15;
		UPDATE accounts SET platform='anthropic' WHERE id=11;
		UPDATE accounts SET type='apikey' WHERE id=12;
		UPDATE accounts SET deleted_at=now() WHERE id=13;
		UPDATE accounts SET expires_at=now()+interval '24 hours' WHERE id IN (1,3,7,8);
		UPDATE accounts SET expires_at=now()+interval '25 hours', overload_until=now() WHERE id=2;
		UPDATE accounts SET rate_limit_reset_at=now()+interval '1 hour' WHERE id=3;
		UPDATE accounts SET overload_probe_state='paused', overload_until=now()+interval '2 hours' WHERE id=4;
		UPDATE accounts SET temp_unschedulable_until=now()+interval '3 hours' WHERE id IN (4,5);
		UPDATE accounts SET expires_at=now() WHERE id=6;
		UPDATE accounts SET status='error', schedulable=false WHERE id=7;
		UPDATE accounts SET status='inactive' WHERE id=8;
		UPDATE accounts SET schedulable=false WHERE id=9;
		UPDATE accounts SET status='unknown' WHERE id=10;`)
	require.NoError(t, err)
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}},
		{Permissions: []string{"accounts.stats.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"oauth"}},
	}}})
	repo := newAccountRepositoryWithSQL(nil, tx, nil)
	result, err := repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	for i := range result {
		result[i].Supply = nil
	}
	require.Equal(t, []service.PoolMembers{
		{Platform: "anthropic", AccountIDs: []int64{11}, Available: 1},
		{Platform: "openai", AccountIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, Available: 2, Paused503: 1, Limited: 1, Failed: 1, Disabled: 1, Expiring24h: 1},
	}, result)
	_, err = tx.Exec("DELETE FROM account_groups WHERE group_id=2 AND account_id <> 1")
	require.NoError(t, err)
	result, err = repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	for i := range result {
		result[i].Supply = nil
	}
	require.Equal(t, []service.PoolMembers{
		{Platform: "openai", AccountIDs: []int64{1}, Available: 1, Expiring24h: 1},
	}, result)
}

func TestScopedPoolMatchesDashboard(t *testing.T) {
	var group int64
	require.NoError(t, integrationDB.QueryRow("INSERT INTO groups(name,platform) VALUES('pool-monitor-availability','openai') RETURNING id").Scan(&group))
	t.Cleanup(func() {
		_, _ = integrationDB.Exec("DELETE FROM accounts WHERE id IN (SELECT account_id FROM account_groups WHERE group_id=$1)", group)
		_, _ = integrationDB.Exec("DELETE FROM groups WHERE id=$1", group)
	})
	_, err := integrationDB.Exec(`
		WITH inserted AS (
			INSERT INTO accounts(name,platform,type,overload_probe_state,expires_at,auto_pause_on_expired)
			SELECT 'pool-'||i, 'openai', CASE WHEN i=1 THEN 'apikey' ELSE 'oauth' END,
			       CASE WHEN i>15 THEN 'paused' WHEN i=2 THEN 'protected' ELSE '' END,
			       CASE WHEN i=3 THEN now()-interval '1 hour' END, i<>3
			FROM generate_series(1,17) i RETURNING id
		)
		INSERT INTO account_groups(account_id,group_id) SELECT id,$1 FROM inserted`, group)
	require.NoError(t, err)
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read", "accounts.stats.read"}, GroupIDs: []int64{group}, AccountTypes: []string{"oauth", "apikey"}},
	}}})
	repo := newAccountRepositoryWithSQL(integrationEntClient, integrationDB, nil)
	check := func(available int) {
		t.Helper()
		want, err := repo.CountAvailability(ctx, "openai", "", "", "", group, "")
		require.NoError(t, err)
		require.Equal(t, service.AccountAvailabilityCounts{Total: 17, Available: available, Paused503: 2}, want)
		rows, total, err := repo.ScopedAdminList(ctx, pagination.PaginationParams{Page: 1, PageSize: 100}, "", "", "", "", 0)
		require.NoError(t, err)
		require.EqualValues(t, want.Total, total)
		var got service.AccountAvailabilityCounts
		for i := range rows {
			got.Count(&rows[i])
		}
		require.Equal(t, want, got)
		pools, err := repo.ScopedPoolMembers(ctx)
		require.NoError(t, err)
		require.Len(t, pools, 1)
		require.Len(t, pools[0].AccountIDs, want.Total)
		require.Equal(t, want.Available, pools[0].Available)
		require.Equal(t, want.Paused503, pools[0].Paused503)
		require.Zero(t, pools[0].Expiring24h)
	}
	check(15)
	_, err = integrationDB.Exec(`UPDATE accounts SET extra='{"quota_limit":10,"quota_used":10}' WHERE type='apikey' AND id IN (SELECT account_id FROM account_groups WHERE group_id=$1)`, group)
	require.NoError(t, err)
	check(14)

	// The monitor must see the same deadline even without accounts.usage.read.
	var fullID int64
	require.NoError(t, integrationDB.QueryRow(`UPDATE accounts
		SET extra=jsonb_build_object('codex_7d_used_percent',100,'codex_7d_reset_at',now()+interval '3 days')
		WHERE id=(SELECT min(id) FROM accounts WHERE type='oauth' AND overload_probe_state <> 'paused'
		AND id IN (SELECT account_id FROM account_groups WHERE group_id=$1)) RETURNING id`, group).Scan(&fullID))
	limited, total, err := repo.ScopedAdminList(ctx, pagination.PaginationParams{Page: 1, PageSize: 1}, "openai", "", "availability_rate_limited", "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, limited, 1)
	require.Equal(t, fullID, limited[0].ID)
	require.NotNil(t, limited[0].RateLimitResetAt)
	require.NotContains(t, limited[0].Extra, "codex_7d_used_percent")
	pools, err := repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	require.Len(t, pools, 1)
	require.Equal(t, 13, pools[0].Available)
	require.Equal(t, 1, pools[0].Limited)
	require.Equal(t, 2, pools[0].Paused503)
	require.Contains(t, pools[0].Supply, service.PoolSupply{ID: fullID, Ready: limited[0].RateLimitResetAt.Unix()})

	_, err = integrationDB.Exec(`UPDATE accounts SET extra = '{"codex_5h_used_percent":40,"codex_7d_used_percent":73,"private":"SECRET"}' WHERE type='oauth' AND id IN (SELECT account_id FROM account_groups WHERE group_id=$1)`, group)
	require.NoError(t, err)
	principal := adminaccess.FromContext(ctx)
	principal.Policy.Rules = append(principal.Policy.Rules, adminaccess.Rule{Permissions: []string{"accounts.usage.read"}, GroupIDs: []int64{group}, AccountTypes: []string{"oauth"}})
	rows, _, err := repo.ScopedAdminList(ctx, pagination.PaginationParams{Page: 1, PageSize: 100}, "", "", "", "", 0)
	require.NoError(t, err)
	require.Len(t, rows, 17)
	for _, row := range rows {
		require.NotContains(t, row.Extra, "private")
		if row.Type == "oauth" {
			require.Equal(t, float64(40), row.Extra["codex_5h_used_percent"])
			require.Equal(t, float64(73), row.Extra["codex_7d_used_percent"])
		} else {
			require.NotContains(t, row.Extra, "codex_5h_used_percent")
		}
	}
}
