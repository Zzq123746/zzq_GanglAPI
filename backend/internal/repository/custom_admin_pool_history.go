package repository

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Subtract elapsed local minutes, preserving the actual offset of a repeated
// DST hour. Truncating directly to time.Hour would misalign half-hour zones.
func poolHistoryHour(now time.Time) time.Time {
	return now.Add(-time.Duration(now.Minute()) * time.Minute).Truncate(time.Minute)
}

func (r *accountRepository) ScopedPoolHistory(ctx context.Context) (*service.PoolHistory, error) {
	return r.readPoolWindow(ctx, 90)
}

func (r *accountRepository) ScopedPoolToday(ctx context.Context) (*service.PoolHistory, error) {
	return r.readPoolWindow(ctx, 1)
}

func (r *accountRepository) readPoolWindow(ctx context.Context, dates int) (*service.PoolHistory, error) {
	principal := adminaccess.RestrictedFromContext(ctx)
	if principal == nil {
		return nil, errors.New("需要受限密钥")
	}
	read := scopedAdminAccountPredicates(principal.Policy, "accounts.read")
	stats := scopedAdminAccountPredicates(principal.Policy, "accounts.stats.read")
	if len(read) == 0 || len(stats) == 0 {
		return nil, errors.New("缺少号池统计范围")
	}
	now := timezone.Now()
	today := timezone.StartOfDay(now)
	currentHour := poolHistoryHour(now)
	start := today.AddDate(0, 0, 1-dates)
	history := &service.PoolHistory{
		Start:       start.Format(time.DateOnly),
		Today:       today.Format(time.DateOnly),
		Timezone:    today.Location().String(),
		CurrentHour: currentHour.Unix(),
		Platforms:   []service.PoolHistoryPlatform{},
	}

	// Reuse the list's complete rule predicates. The same statement determines
	// membership and traffic so a concurrent group edit cannot change the scope.
	pg := entsql.Dialect(dialect.Postgres)
	scope := pg.Select(dbaccount.FieldID, dbaccount.FieldPlatform).From(pg.Table(dbaccount.Table))
	dbaccount.And(dbaccount.DeletedAtIsNil(), dbaccount.Or(read...), dbaccount.Or(stats...))(scope)
	args := []any{history.Timezone, start, now, currentHour}
	// Keep account-level grouping inside the recent reference window. Only
	// distinct counts leave SQL. Never infer past activity from today's pool.
	scope.SetTotal(len(args))
	query, scopeArgs := scope.Query()
	if err := scope.Err(); err != nil {
		return nil, err
	}
	rows, err := r.sql.QueryContext(ctx, `
		WITH authorized AS (`+query+`),
		members AS (
			SELECT platform, array_agg(id ORDER BY id) AS ids
			FROM authorized GROUP BY platform
		), buckets AS (
			SELECT a.platform, (u.created_at AT TIME ZONE $1)::date AS day,
				date_bin('1 hour', u.created_at, $4::timestamptz) AS hour_start,
				CASE WHEN u.created_at >= $4::timestamptz - interval '672 hours' THEN a.id END AS active_id,
				COUNT(*) AS requests,
				SUM(u.input_tokens::bigint + u.output_tokens + u.cache_creation_tokens + u.cache_read_tokens) AS tokens
			FROM authorized a JOIN usage_logs u ON u.account_id = a.id
			WHERE u.created_at >= $2 AND u.created_at <= $3
			GROUP BY 1, 2, 3, 4
		), daily AS (
			SELECT platform, day, SUM(requests) AS requests, SUM(tokens) AS tokens
			FROM buckets GROUP BY platform, day
		), hourly AS (
			SELECT platform, EXTRACT(EPOCH FROM hour_start)::bigint AS hour_at,
				COUNT(DISTINCT active_id) AS active_accounts,
				SUM(requests) AS requests, SUM(tokens) AS tokens
			FROM buckets
			GROUP BY 1, 2
		), day_data AS (
			SELECT platform, json_agg(json_build_object(
				'date', day, 'requests', requests, 'tokens', tokens
			) ORDER BY day) AS days
			FROM daily GROUP BY platform
		), hour_data AS (
			SELECT platform, json_agg(json_build_object(
				'at', hour_at, 'requests', requests, 'tokens', tokens, 'active_accounts', active_accounts
			) ORDER BY hour_at) AS hours
			FROM hourly GROUP BY platform
		)
		SELECT platform, ids, COALESCE(days, '[]'::json), COALESCE(hours, '[]'::json)
		FROM members
		LEFT JOIN day_data USING (platform)
		LEFT JOIN hour_data USING (platform)
		ORDER BY platform
	`, append(args, scopeArgs...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var platform service.PoolHistoryPlatform
		var days, hours []byte
		if err := rows.Scan(&platform.Platform, pq.Array(&platform.AccountIDs), &days, &hours); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(days, &platform.Days); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(hours, &platform.Hours); err != nil {
			return nil, err
		}
		platform.Accounts = len(platform.AccountIDs)
		history.Platforms = append(history.Platforms, platform)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return history, nil
}
