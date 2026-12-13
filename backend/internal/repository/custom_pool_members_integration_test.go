//go:build integration

package repository

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestScopedPoolMembersPostgresRefresh(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
		CREATE TEMP TABLE accounts(id bigint, platform text, type text, deleted_at timestamptz,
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
		UPDATE accounts SET overload_until=now()+interval '2 hours' WHERE id=4;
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
	require.Equal(t, []service.PoolMembers{
		{Platform: "anthropic", AccountIDs: []int64{11}, Available: 1},
		{Platform: "openai", AccountIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, Available: 2, Limited: 3, Failed: 3, Disabled: 2, Expiring24h: 1},
	}, result)
	_, err = tx.Exec("DELETE FROM account_groups WHERE group_id=2 AND account_id <> 1")
	require.NoError(t, err)
	result, err = repo.ScopedPoolMembers(ctx)
	require.NoError(t, err)
	require.Equal(t, []service.PoolMembers{
		{Platform: "openai", AccountIDs: []int64{1}, Available: 1, Expiring24h: 1},
	}, result)
}
