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
	"github.com/Wei-Shaw/sub2api/internal/service"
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
	scope := pg.Select(dbaccount.FieldID, dbaccount.FieldPlatform, dbaccount.FieldType, dbaccount.FieldStatus, dbaccount.FieldSchedulable,
		dbaccount.FieldOverloadProbeState, dbaccount.FieldAutoPauseOnExpired,
		dbaccount.FieldExpiresAt, dbaccount.FieldRateLimitResetAt, dbaccount.FieldOverloadUntil,
		dbaccount.FieldTempUnschedulableUntil).From(pg.Table(dbaccount.Table))
	scope.AppendSelectExpr(entsql.Expr(scopedQuotaProjection(scope)))
	scope.OrderBy(dbaccount.FieldPlatform, dbaccount.FieldID)
	dbaccount.And(dbaccount.DeletedAtIsNil(), dbaccount.Or(read...), dbaccount.Or(stats...))(scope)
	query, args := scope.Query()
	if err := scope.Err(); err != nil {
		return nil, err
	}
	rows, err := r.sql.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := []service.PoolMembers{}
	expiring := time.Now().Add(24 * time.Hour)
	for rows.Next() {
		var a service.Account
		var quota []byte
		if err := rows.Scan(&a.ID, &a.Platform, &a.Type, &a.Status, &a.Schedulable, &a.OverloadProbeState, &a.AutoPauseOnExpired,
			&a.ExpiresAt, &a.RateLimitResetAt, &a.OverloadUntil, &a.TempUnschedulableUntil, &quota); err != nil {
			return nil, err
		}
		if a.SupportsAccountQuota() || a.IsOpenAIOAuth() {
			if err := json.Unmarshal(quota, &a.Extra); err != nil {
				return nil, err
			}
		}
		if len(result) == 0 || result[len(result)-1].Platform != a.Platform {
			result = append(result, service.PoolMembers{Platform: a.Platform})
		}
		m := &result[len(result)-1]
		m.AccountIDs = append(m.AccountIDs, a.ID)
		var counts service.AccountAvailabilityCounts
		counts.Count(&a)
		m.Available += counts.Available
		m.Paused503 += counts.Paused503
		m.Limited += counts.RateLimited
		m.Failed += counts.Errors
		m.Disabled += counts.Unschedulable
		if counts.Available == 1 || (a.Status == service.StatusActive && a.Schedulable && counts.Paused503 == 0 &&
			(a.IsRateLimited() || a.IsOverloaded() || (a.TempUnschedulableUntil != nil && a.TempUnschedulableUntil.After(time.Now()))) &&
			(!a.SupportsAccountQuota() || !a.IsQuotaExceeded())) {
			entry := service.PoolSupply{ID: a.ID}
			limit, _ := a.EffectiveRateLimit(time.Now())
			for _, until := range []*time.Time{limit, a.OverloadUntil, a.TempUnschedulableUntil} {
				if until != nil && until.After(time.Now()) {
					entry.Ready = max(entry.Ready, until.Unix())
				}
			}
			if a.AutoPauseOnExpired && a.ExpiresAt != nil {
				entry.Expires = a.ExpiresAt.Unix()
			}
			m.Supply = append(m.Supply, entry)
		}
		if counts.Available == 1 && a.AutoPauseOnExpired && a.ExpiresAt != nil && !a.ExpiresAt.After(expiring) {
			m.Expiring24h++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
