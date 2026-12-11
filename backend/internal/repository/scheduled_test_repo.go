package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// --- Plan Repository ---

type scheduledTestPlanRepository struct {
	db *sql.DB
}

func NewScheduledTestPlanRepository(db *sql.DB) service.ScheduledTestPlanRepository {
	return &scheduledTestPlanRepository{db: db}
}

func (r *scheduledTestPlanRepository) Create(ctx context.Context, plan *service.ScheduledTestPlan) (*service.ScheduledTestPlan, error) {
	row := r.db.QueryRowContext(ctx, `
		INSERT INTO scheduled_test_plans (account_id, model_id, cron_expression, enabled, max_results, auto_recover, next_run_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW(), NOW())
		RETURNING id, account_id, model_id, cron_expression, enabled, max_results, auto_recover, last_run_at, next_run_at, created_at, updated_at, overload_managed, protection_started_at, protection_ended_at, protection_disabled
	`, plan.AccountID, plan.ModelID, plan.CronExpression, plan.Enabled, plan.MaxResults, plan.AutoRecover, plan.NextRunAt)
	return scanPlan(row)
}

func (r *scheduledTestPlanRepository) GetByID(ctx context.Context, id int64) (*service.ScheduledTestPlan, error) {
	row := r.db.QueryRowContext(ctx, `
		SELECT id, account_id, model_id, cron_expression, enabled, max_results, auto_recover, last_run_at, next_run_at, created_at, updated_at, overload_managed, protection_started_at, protection_ended_at, protection_disabled
		FROM scheduled_test_plans WHERE id = $1
	`, id)
	return scanPlan(row)
}

func (r *scheduledTestPlanRepository) ListByAccountID(ctx context.Context, accountID int64) ([]*service.ScheduledTestPlan, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, account_id, model_id, cron_expression, enabled, max_results, auto_recover, last_run_at, next_run_at, created_at, updated_at, overload_managed, protection_started_at, protection_ended_at, protection_disabled
		FROM scheduled_test_plans WHERE account_id = $1
		ORDER BY created_at DESC
	`, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanPlans(rows)
}

func (r *scheduledTestPlanRepository) ListDue(ctx context.Context, now time.Time) ([]*service.ScheduledTestPlan, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, account_id, model_id, cron_expression, enabled, max_results, auto_recover, last_run_at, next_run_at, created_at, updated_at, overload_managed, protection_started_at, protection_ended_at, protection_disabled
		FROM scheduled_test_plans
		WHERE enabled = true AND next_run_at <= $1
		  AND (lease_until IS NULL OR lease_until <= $1)
		  AND (NOT overload_managed OR EXISTS (SELECT 1 FROM accounts a WHERE a.id=account_id
		       AND a.deleted_at IS NULL AND a.overload_probe_state='paused'))
		ORDER BY next_run_at ASC
	`, now)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanPlans(rows)
}

func (r *scheduledTestPlanRepository) Update(ctx context.Context, plan *service.ScheduledTestPlan) (*service.ScheduledTestPlan, error) {
	row := r.db.QueryRowContext(ctx, `
		UPDATE scheduled_test_plans
		SET overload_custom_cron = overload_custom_cron OR (overload_managed AND cron_expression <> $3), model_id = $2, cron_expression = $3::text, enabled = (overload_managed OR $4), max_results = $5, auto_recover = $6, next_run_at = CASE
		        WHEN NOT overload_managed THEN $7::timestamptz
		        WHEN cron_expression = $3 THEN next_run_at
		        ELSE overload_next_recovery($3,protection_started_at,protection_ended_at,now(),$7) END,
		    updated_at = NOW()
		WHERE id = $1
		RETURNING id, account_id, model_id, cron_expression, enabled, max_results, auto_recover, last_run_at, next_run_at, created_at, updated_at, overload_managed, protection_started_at, protection_ended_at, protection_disabled
	`, plan.ID, plan.ModelID, plan.CronExpression, plan.Enabled, plan.MaxResults, plan.AutoRecover, plan.NextRunAt)
	return scanPlan(row)
}

func (r *scheduledTestPlanRepository) Delete(ctx context.Context, id int64) error {
	result, err := r.db.ExecContext(ctx, `DELETE FROM scheduled_test_plans WHERE id = $1 AND NOT overload_managed`, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (r *scheduledTestPlanRepository) ClaimDue(ctx context.Context, id int64, expected, lease time.Time) (bool, error) {
	result, err := r.db.ExecContext(ctx, "UPDATE scheduled_test_plans SET lease_until=$3 WHERE id=$1 AND enabled AND next_run_at=$2 AND (lease_until IS NULL OR lease_until<=now())", id, expected, lease)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (r *scheduledTestPlanRepository) UpdateAfterRun(ctx context.Context, id int64, lease, due time.Time, lastRunAt *time.Time, nextRunAt time.Time) error {
	_, err := r.db.ExecContext(ctx, `
		UPDATE scheduled_test_plans SET last_run_at = COALESCE($2,last_run_at),
		    next_run_at = CASE WHEN next_run_at IS DISTINCT FROM $5 THEN next_run_at
		        WHEN overload_managed THEN overload_next_recovery(cron_expression,protection_started_at,protection_ended_at,now(),$3)
		        ELSE $3::timestamptz END, lease_until = NULL, updated_at = NOW()
		WHERE id = $1 AND lease_until=$4
	`, id, lastRunAt, nextRunAt, lease, due)
	return err
}

// --- Result Repository ---

type scheduledTestResultRepository struct {
	db *sql.DB
}

func NewScheduledTestResultRepository(db *sql.DB) service.ScheduledTestResultRepository {
	return &scheduledTestResultRepository{db: db}
}

func (r *scheduledTestResultRepository) Create(ctx context.Context, result *service.ScheduledTestResult) (*service.ScheduledTestResult, error) {
	row := r.db.QueryRowContext(ctx, `
		INSERT INTO scheduled_test_results (plan_id, status, response_text, error_message, latency_ms, started_at, finished_at, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NOW())
		RETURNING id, plan_id, status, response_text, error_message, latency_ms, started_at, finished_at, created_at
	`, result.PlanID, result.Status, result.ResponseText, result.ErrorMessage, result.LatencyMs, result.StartedAt, result.FinishedAt)

	out := &service.ScheduledTestResult{}
	if err := row.Scan(
		&out.ID, &out.PlanID, &out.Status, &out.ResponseText, &out.ErrorMessage,
		&out.LatencyMs, &out.StartedAt, &out.FinishedAt, &out.CreatedAt,
	); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *scheduledTestResultRepository) ListByPlanID(ctx context.Context, planID int64, limit int) ([]*service.ScheduledTestResult, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, plan_id, status, response_text, error_message, latency_ms, started_at, finished_at, created_at
		FROM scheduled_test_results
		WHERE plan_id = $1
		ORDER BY created_at DESC
		LIMIT $2
	`, planID, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var results []*service.ScheduledTestResult
	for rows.Next() {
		r := &service.ScheduledTestResult{}
		if err := rows.Scan(
			&r.ID, &r.PlanID, &r.Status, &r.ResponseText, &r.ErrorMessage,
			&r.LatencyMs, &r.StartedAt, &r.FinishedAt, &r.CreatedAt,
		); err != nil {
			return nil, err
		}
		results = append(results, r)
	}
	return results, rows.Err()
}

// Read boundaries and results in one snapshot, including rounds with no tests.
func (r *scheduledTestResultRepository) ListRecoveryRounds(ctx context.Context, planID int64) ([]service.RecoveryRound, error) {
	rows, err := r.db.QueryContext(ctx, `
        WITH recent AS (
            SELECT id, started_at, ended_at, disabled FROM overload_recovery_rounds
            WHERE plan_id = $1 ORDER BY started_at DESC LIMIT 20
        ), groups AS (
            SELECT * FROM recent
            UNION ALL SELECT NULL, NULL, NULL, false
        )
        SELECT g.started_at, g.ended_at, g.disabled, coalesce(tests.results, '[]'::jsonb)
        FROM groups g LEFT JOIN LATERAL (
            SELECT jsonb_agg(to_jsonb(t) ORDER BY finished_at, id) AS results FROM (
                SELECT id, plan_id, started_at, finished_at, created_at, status, latency_ms,
                    response_text, error_message, recovery_streak, recovery_target
                FROM scheduled_test_results
                WHERE recovery_round_id = g.id
                    OR (g.id IS NULL AND plan_id = $1 AND recovery_round_id IS NULL)
                ORDER BY finished_at DESC, id DESC LIMIT 100
            ) t
        ) tests ON true
        WHERE g.id IS NOT NULL OR tests.results IS NOT NULL
        ORDER BY g.started_at DESC NULLS LAST`, planID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	rounds := make([]service.RecoveryRound, 0)
	for rows.Next() {
		var round service.RecoveryRound
		var results []byte
		if err := rows.Scan(&round.StartedAt, &round.EndedAt, &round.Disabled, &results); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(results, &round.Results); err != nil {
			return nil, err
		}
		rounds = append(rounds, round)
	}
	return rounds, rows.Err()
}

func (r *scheduledTestResultRepository) PruneOldResults(ctx context.Context, planID int64, keepCount int) error {
	_, err := r.db.ExecContext(ctx, `
		DELETE FROM scheduled_test_results
		WHERE id IN (
			SELECT id FROM (
				SELECT id, ROW_NUMBER() OVER (PARTITION BY plan_id ORDER BY created_at DESC) AS rn
				FROM scheduled_test_results
				WHERE plan_id = $1
			) ranked
			WHERE rn > $2
		)
	`, planID, keepCount)
	return err
}

// --- scan helpers ---

type scannable interface {
	Scan(dest ...any) error
}

func scanPlan(row scannable) (*service.ScheduledTestPlan, error) {
	p := &service.ScheduledTestPlan{}
	if err := row.Scan(
		&p.ID, &p.AccountID, &p.ModelID, &p.CronExpression, &p.Enabled, &p.MaxResults, &p.AutoRecover,
		&p.LastRunAt, &p.NextRunAt, &p.CreatedAt, &p.UpdatedAt, &p.OverloadManaged, &p.ProtectionStartedAt, &p.ProtectionEndedAt, &p.ProtectionDisabled,
	); err != nil {
		return nil, err
	}
	return p, nil
}

func scanPlans(rows *sql.Rows) ([]*service.ScheduledTestPlan, error) {
	var plans []*service.ScheduledTestPlan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}
