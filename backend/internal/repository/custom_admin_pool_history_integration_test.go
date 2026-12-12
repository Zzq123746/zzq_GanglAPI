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
		VALUES (1,$1),(1,$2),(1,$3),(2,$3),(3,$3),(5,$3),(6,$3),(7,$3),(7,$4),(1,$5)`,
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
			{Date: today.Format(time.DateOnly), Requests: 2, Tokens: 20},
		}, Hours: []service.PoolHistoryHour{
			{At: start.Unix(), Requests: 1, Tokens: 10},
			{At: start.Add(time.Hour).Unix(), Requests: 1, Tokens: 10},
			{At: today.Unix(), Requests: 2, Tokens: 20},
		}},
	}, result.Platforms)
}
