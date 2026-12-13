//go:build integration

package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestPoolCachePostgresLifecycle(t *testing.T) {
	tx, err := integrationDB.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec(`CREATE TEMP TABLE scoped_admin_api_keys (
		id varchar(24) PRIMARY KEY, name text DEFAULT 'monitor', created_by bigint DEFAULT 7,
		policy jsonb NOT NULL, enabled boolean DEFAULT true,
		expires_at timestamptz, deleted_at timestamptz, revoked_at timestamptz
	)`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("261_gangl_pool_forecasts.sql")
	require.NoError(t, err)
	_, err = tx.Exec(strings.Replace(string(migration), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE", 1))
	require.NoError(t, err)
	policy := adminaccess.Policy{Rules: []adminaccess.Rule{
		{Permissions: []string{"accounts.read"}, AccountTypes: []string{"oauth"}, AllGroups: true},
		{Permissions: []string{"accounts.stats.read"}, AccountTypes: []string{"oauth"}, GroupIDs: []int64{3}},
	}}
	raw, err := json.Marshal(policy)
	require.NoError(t, err)
	_, err = tx.Exec(`INSERT INTO scoped_admin_api_keys(id, policy)
		SELECT n::text, $1::jsonb FROM generate_series(1,27) AS n`, string(raw))
	require.NoError(t, err)

	ctx := context.Background()
	repo := newAccountRepositoryWithSQL(nil, tx, nil)
	history, err := repo.LoadPoolCache(ctx, "1")
	require.NoError(t, err)
	require.Nil(t, history)
	history = &service.PoolHistory{SampledAt: 100, Platforms: []service.PoolHistoryPlatform{
		{Platform: "openai", AccountIDs: []int64{9}, Accounts: 1, Health: &service.PoolMembers{Available: 1}},
	}}
	require.NoError(t, repo.SavePoolCache(ctx, "1", history))
	history.SampledAt++
	require.NoError(t, repo.SavePoolCache(ctx, "1", history))
	saved, err := repo.LoadPoolCache(ctx, "1")
	require.NoError(t, err)
	require.Equal(t, history, saved)
	due, err := repo.DuePoolMonitors(ctx)
	require.NoError(t, err)
	require.Empty(t, due)

	_, err = tx.Exec(`
		INSERT INTO gangl_pool_forecasts(key_id, history, sampled_at)
			SELECT id, '{}'::jsonb, NOW() - (id::integer+2)*INTERVAL '1 minute'
			FROM scoped_admin_api_keys WHERE id <> '1';
		UPDATE scoped_admin_api_keys SET enabled=false WHERE id='20';
		UPDATE scoped_admin_api_keys SET revoked_at=NOW() WHERE id='21';
		UPDATE scoped_admin_api_keys SET deleted_at=NOW() WHERE id='22';
		UPDATE scoped_admin_api_keys SET expires_at=NOW() WHERE id='23';
		UPDATE scoped_admin_api_keys SET policy=policy||'{"full_access":true}'::jsonb WHERE id='24';
		UPDATE scoped_admin_api_keys SET policy=policy #- '{rules,1}' WHERE id='25';
		UPDATE scoped_admin_api_keys SET policy=policy #- '{rules,0}' WHERE id='26';
		UPDATE scoped_admin_api_keys SET policy='{"rules":null}' WHERE id='27';
	`)
	require.NoError(t, err)
	saved, err = repo.LoadPoolCache(ctx, "20")
	require.NoError(t, err)
	require.Nil(t, saved)
	require.Error(t, repo.SavePoolCache(ctx, "20", history))
	due, err = repo.DuePoolMonitors(ctx)
	require.NoError(t, err)
	require.Len(t, due, 16)
	for i, principal := range due {
		require.Equal(t, adminaccess.Principal{KeyID: fmt.Sprint(19 - i), KeyName: "monitor", CreatorID: 7, Policy: policy}, principal)
		require.NoError(t, repo.SavePoolCache(ctx, principal.KeyID, history))
	}
	due, err = repo.DuePoolMonitors(ctx)
	require.NoError(t, err)
	require.Len(t, due, 2)
	require.Equal(t, "3", due[0].KeyID)
	require.Equal(t, "2", due[1].KeyID)
	require.NoError(t, repo.TouchPoolCache(ctx, "3"))
	due, err = repo.DuePoolMonitors(ctx)
	require.NoError(t, err)
	require.Len(t, due, 1)
	require.Equal(t, "2", due[0].KeyID)
	_, err = tx.Exec("DELETE FROM scoped_admin_api_keys WHERE id='1'")
	require.NoError(t, err)
	var count int
	require.NoError(t, tx.QueryRow("SELECT count(*) FROM gangl_pool_forecasts").Scan(&count))
	require.Equal(t, 18, count)
}
