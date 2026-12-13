package repository

import (
	"context"
	"errors"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbaccount "github.com/Wei-Shaw/sub2api/ent/account"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// ScopedPoolMembers rechecks the history scope and current capacity in one
// snapshot, without scanning usage logs or loading account credentials.
func (r *accountRepository) ScopedPoolMembers(ctx context.Context) ([]service.PoolMembers, error) {
	principal := adminaccess.RestrictedFromContext(ctx)
	if principal == nil {
		return nil, errors.New("需要受限密钥")
	}
	read := scopedAdminAccountPredicates(principal.Policy, "accounts.read")
	stats := scopedAdminAccountPredicates(principal.Policy, "accounts.stats.read")
	if len(read) == 0 || len(stats) == 0 {
		return nil, errors.New("缺少号池统计范围")
	}

	pg := entsql.Dialect(dialect.Postgres)
	scope := pg.Select(dbaccount.FieldID, dbaccount.FieldPlatform, dbaccount.FieldStatus, dbaccount.FieldSchedulable,
		dbaccount.FieldExpiresAt, dbaccount.FieldRateLimitResetAt, dbaccount.FieldOverloadUntil,
		dbaccount.FieldTempUnschedulableUntil).From(pg.Table(dbaccount.Table))
	dbaccount.And(dbaccount.DeletedAtIsNil(), dbaccount.Or(read...), dbaccount.Or(stats...))(scope)
	query, args := scope.Query()
	if err := scope.Err(); err != nil {
		return nil, err
	}
	rows, err := r.sql.QueryContext(ctx, `
		WITH authorized AS (`+query+`),
		classified AS (
			SELECT platform, id, expires_at, CASE
				WHEN status = 'inactive' OR (status = 'active' AND NOT schedulable) THEN 'disabled'
				WHEN status IS DISTINCT FROM 'active' OR expires_at <= now() THEN 'failed'
				WHEN greatest(rate_limit_reset_at, overload_until, temp_unschedulable_until) > now() THEN 'limited'
				ELSE 'available'
			END AS health
			FROM authorized
		)
		SELECT platform, array_agg(id ORDER BY id),
			count(*) FILTER (WHERE health = 'available'),
			count(*) FILTER (WHERE health = 'limited'),
			count(*) FILTER (WHERE health = 'failed'),
			count(*) FILTER (WHERE health = 'disabled'),
			count(*) FILTER (WHERE health = 'available' AND expires_at <= now() + interval '24 hours')
		FROM classified
		GROUP BY platform ORDER BY platform
	`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []service.PoolMembers{}
	for rows.Next() {
		var m service.PoolMembers
		if err := rows.Scan(&m.Platform, pq.Array(&m.AccountIDs), &m.Available, &m.Limited, &m.Failed, &m.Disabled, &m.Expiring24h); err != nil {
			return nil, err
		}
		result = append(result, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
