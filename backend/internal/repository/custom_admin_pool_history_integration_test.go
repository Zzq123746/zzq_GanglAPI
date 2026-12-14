//go:build integration

package repository

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestScopedPoolHistoryPostgresIntersection(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
		CREATE TEMP TABLE accounts(id bigint, platform text, type text, deleted_at timestamptz);
		CREATE TEMP TABLE account_groups(account_id bigint, group_id bigint);
		CREATE TEMP TABLE usage_logs(account_id bigint, created_at timestamptz,
			input_tokens int DEFAULT 1, output_tokens int DEFAULT 2, cache_creation_tokens int DEFAULT 3, cache_read_tokens int DEFAULT 4);
		INSERT INTO accounts VALUES (1,'openai','oauth',NULL),(2,'openai','oauth',NULL),(3,'openai','oauth',NULL),
			(4,'anthropic','oauth',NULL),(5,'openai','oauth',now()),(6,'openai','apikey',NULL),(7,'openai','oauth',NULL);
		INSERT INTO account_groups VALUES (1,1),(1,2),(2,1),(3,2),(4,1),(4,2),(5,1),(5,2),(6,1),(6,2),(7,1),(7,2);`)
	require.NoError(t, err)
	today := timezone.Today()
	start := today.AddDate(0, 0, -89)
	_, err = tx.Exec(`INSERT INTO usage_logs(account_id,created_at)
		VALUES (1,$1),(1,$2),(1,$3),(2,$3),(3,$3),(5,$3),(6,$3),(7,$3),(7,$3),(7,$4),(1,$5)`,
		start.Add(-time.Second), start, today, today.AddDate(0, 0, 1), start.Add(90*time.Minute))
	require.NoError(t, err)

	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}},
		{Permissions: []string{"accounts.stats.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"oauth"}},
	}}})
	result, err := newAccountRepositoryWithSQL(nil, tx, nil).ScopedPoolHistory(ctx)
	require.NoError(t, err)
	require.Equal(t, []service.PoolHistoryPlatform{
		{Platform: "anthropic", AccountIDs: []int64{4}, Accounts: 1, Days: []service.PoolHistoryDay{}, Hours: []service.PoolHistoryHour{}},
		{Platform: "openai", AccountIDs: []int64{1, 7}, Accounts: 2, Days: []service.PoolHistoryDay{
			{Date: start.Format(time.DateOnly), Requests: 2, Tokens: 20},
			{Date: today.Format(time.DateOnly), Requests: 3, Tokens: 30},
		}, Hours: []service.PoolHistoryHour{
			{At: start.Unix(), Requests: 1, Tokens: 10},
			{At: start.Add(time.Hour).Unix(), Requests: 1, Tokens: 10},
			{At: today.Unix(), Requests: 3, Tokens: 30, ActiveAccounts: 2},
		}},
	}, result.Platforms)
}

func TestScopedPoolLoadIntersectsUsageAndStats(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`
 CREATE TEMP TABLE accounts(id bigint, platform text, type text, deleted_at timestamptz,parent_account_id bigint, extra jsonb);
 CREATE TEMP TABLE account_groups(account_id bigint, group_id bigint);
 CREATE TEMP TABLE usage_logs(account_id bigint,created_at timestamptz,input_tokens int DEFAULT 1, output_tokens int DEFAULT 2,cache_creation_tokens int DEFAULT 3,cache_read_tokens int DEFAULT 4);
 INSERT INTO accounts SELECT id,'openai','oauth',NULL,NULL,jsonb_build_object(
 'codex_usage_updated_at',now()-interval '2 minutes','codex_5h_reset_at',now()+interval '2 hours',
 'codex_7d_reset_at',now()+interval '5 days','codex_5h_used_percent',40,'codex_7d_used_percent',73)
 FROM generate_series(1,3) id;
 INSERT INTO account_groups VALUES(1,1),(1,2),(2,1),(3,2);
 INSERT INTO usage_logs(account_id,created_at) VALUES (1,now()-interval '30 hours'),(1,now()-interval '1 hour 10 minutes'),(1,now()-interval '8 minutes'),(1,now()-interval '30 seconds'),(2,now()-interval '30 minutes'),(3,now()-interval '1 minute');`)
	require.NoError(t, err)
	principal := &adminaccess.Principal{Policy: adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read", "accounts.stats.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}},
		{Permissions: []string{"accounts.usage.read"}, GroupIDs: []int64{2}, AccountTypes: []string{"oauth"}},
	}}}
	ctx := adminaccess.WithPrincipal(context.Background(), principal)
	repo := newAccountRepositoryWithSQL(nil, tx, nil)
	m := []service.PoolMembers{{Platform: "openai", AccountIDs: []int64{1, 2}}}
	loads, err := repo.ScopedPoolLoad(ctx, time.Now(), m)
	require.NoError(t, err)
	p := loads["openai"]
	require.EqualValues(t, 20, p.Ten)
	require.EqualValues(t, 30, p.Hour)
	require.Len(t, p.Samples, 1)
	sample := p.Samples[1]
	require.EqualValues(t, 20, sample.FiveUsed)
	require.EqualValues(t, 30, sample.WeekUsed)
	require.EqualValues(t, 10, sample.After)
	principal.Policy.Rules = principal.Policy.Rules[:1]
	loads, err = repo.ScopedPoolLoad(ctx, time.Now(), m)
	require.NoError(t, err)
	require.Empty(t, loads["openai"].Samples)
	require.EqualValues(t, 30, loads["openai"].Usage[1].Five)
	require.EqualValues(t, 40, loads["openai"].Usage[1].Week)
	// The shadow is still in the inventory. Its log counts only against the
	// scoped parent, and never changes the pool-wide request totals.
	principal.Policy.Rules = append(principal.Policy.Rules, adminaccess.Rule{Permissions: []string{"accounts.usage.read"}, GroupIDs: []int64{1}, AccountTypes: []string{"oauth"}})
	_, err = tx.Exec("UPDATE accounts SET parent_account_id=1 WHERE id=2")
	require.NoError(t, err)
	loads, err = repo.ScopedPoolLoad(ctx, time.Now(), m)
	require.NoError(t, err)
	p = loads["openai"]
	require.Len(t, p.Samples, 1)
	require.True(t, p.Shared[2])
	require.EqualValues(t, 30, p.Hour)
	require.EqualValues(t, 30, p.Samples[1].FiveUsed)
	require.EqualValues(t, 40, p.Samples[1].WeekUsed)
	require.EqualValues(t, 10, p.Usage[1].WeekAfter)
	_, err = tx.Exec("UPDATE accounts SET parent_account_id=NULL,extra='{}' WHERE id=2")
	require.NoError(t, err)
	loads, err = repo.ScopedPoolLoad(ctx, time.Now(), m)
	require.NoError(t, err)
	require.Len(t, loads["openai"].Samples, 2)
	require.EqualValues(t, 10, loads["openai"].Usage[2].Five)
}
