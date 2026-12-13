package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Both permissions need usable resource rules; ScopedPoolMembers enforces
// their intersection per account before the service can reuse a snapshot.
const poolMonitorEligible = `
	k.enabled AND k.deleted_at IS NULL AND k.revoked_at IS NULL
	AND (k.expires_at IS NULL OR k.expires_at > NOW())
	AND COALESCE(k.policy->'full_access', 'false'::jsonb) = 'false'::jsonb
	AND (
		SELECT bool_or(rule->'permissions' ? 'accounts.read')
		   AND bool_or(rule->'permissions' ? 'accounts.stats.read')
		FROM jsonb_array_elements(CASE WHEN jsonb_typeof(k.policy->'rules') = 'array'
			THEN k.policy->'rules' ELSE '[]'::jsonb END) AS rule
		WHERE jsonb_typeof(rule->'permissions') = 'array'
		  AND rule->'account_types'->>0 IS NOT NULL
		  AND (rule->'all_groups' = 'true'::jsonb OR rule->'include_ungrouped' = 'true'::jsonb
		       OR rule->'group_ids'->>0 IS NOT NULL)
	)`

func (r *accountRepository) LoadPoolCache(ctx context.Context, keyID string) (*service.PoolHistory, error) {
	var raw []byte
	err := scanSingleRow(ctx, r.sql, `
		SELECT f.history FROM gangl_pool_forecasts f
		JOIN scoped_admin_api_keys k ON k.id=f.key_id
		WHERE f.key_id=$1 AND `+poolMonitorEligible, []any{keyID}, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var history service.PoolHistory
	if err := json.Unmarshal(raw, &history); err != nil {
		return nil, err
	}
	return &history, nil
}

func (r *accountRepository) TouchPoolCache(ctx context.Context, keyID string) error {
	_, err := r.sql.ExecContext(ctx, `
		UPDATE gangl_pool_forecasts f SET sampled_at=NOW()
		FROM scoped_admin_api_keys k WHERE f.key_id=k.id AND k.id=$1 AND `+poolMonitorEligible, keyID)
	return err
}

func (r *accountRepository) SavePoolCache(ctx context.Context, keyID string, data *service.PoolHistory) error {
	if data == nil {
		return errors.New("号池统计为空")
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	result, err := r.sql.ExecContext(ctx, `
		INSERT INTO gangl_pool_forecasts (key_id, history, sampled_at)
		SELECT k.id, $2::jsonb, NOW() FROM scoped_admin_api_keys k
		WHERE k.id=$1 AND `+poolMonitorEligible+`
		ON CONFLICT (key_id) DO UPDATE SET history=EXCLUDED.history, sampled_at=EXCLUDED.sampled_at`, keyID, string(raw))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New("号池统计授权已失效")
	}
	return nil
}

func (r *accountRepository) DuePoolMonitors(ctx context.Context) ([]adminaccess.Principal, error) {
	rows, err := r.sql.QueryContext(ctx, `
		WITH eligible AS (
			SELECT f.key_id, f.sampled_at, k.name, k.created_by, k.policy
			FROM gangl_pool_forecasts f JOIN scoped_admin_api_keys k ON k.id=f.key_id
			WHERE `+poolMonitorEligible+`
		), removed AS (
			DELETE FROM gangl_pool_forecasts f
			WHERE NOT EXISTS (SELECT 1 FROM eligible e WHERE e.key_id=f.key_id)
		)
		SELECT key_id, name, created_by, policy FROM eligible
		WHERE sampled_at <= NOW() - INTERVAL '4 minutes'
		ORDER BY sampled_at, key_id LIMIT 16`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var principals []adminaccess.Principal
	for rows.Next() {
		var principal adminaccess.Principal
		var raw []byte
		if err := rows.Scan(&principal.KeyID, &principal.KeyName, &principal.CreatorID, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &principal.Policy); err != nil {
			return nil, err
		}
		principals = append(principals, principal)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return principals, nil
}
