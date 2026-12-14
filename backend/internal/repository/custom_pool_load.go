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
	"github.com/lib/pq"
)

// ScopedPoolLoad reads passive observations with a third, independent permission.
// The second query batches all windows and rechecks the traffic scope.
func (r *accountRepository) ScopedPoolLoad(ctx context.Context, now time.Time, members []service.PoolMembers) (map[string]service.PoolLoad, error) {
	p := adminaccess.RestrictedFromContext(ctx)
	if p == nil {
		return nil, errors.New("需要受限密钥")
	}
	read := scopedAdminAccountPredicates(p.Policy, "accounts.read")
	stats := scopedAdminAccountPredicates(p.Policy, "accounts.stats.read")
	usage := scopedAdminAccountPredicates(p.Policy, "accounts.usage.read")
	if len(read) == 0 || len(stats) == 0 {
		return nil, errors.New("缺少号池统计范围")
	}
	pg := entsql.Dialect(dialect.Postgres)
	samples := map[int64]service.PoolTokenSample{}
	if len(usage) > 0 {
		q := pg.Select(dbaccount.FieldID).From(pg.Table(dbaccount.Table))
		q.AppendSelectExpr(entsql.Expr(scopedUsageProjection(q)))
		dbaccount.And(dbaccount.DeletedAtIsNil(), dbaccount.PlatformEQ("openai"), dbaccount.TypeEQ("oauth"), dbaccount.ParentAccountIDIsNil(), dbaccount.Or(read...), dbaccount.Or(stats...), dbaccount.Or(usage...))(q)
		query, args := q.Query()
		if err := q.Err(); err != nil {
			return nil, err
		}
		rows, err := r.sql.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				return nil, err
			}
			var sample service.PoolTokenSample
			// Keep authorization distinct from the quality of each window.
			if err := json.Unmarshal(raw, &sample); err != nil {
				sample = service.PoolTokenSample{}
			}
			samples[id] = sample
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	result := map[string]service.PoolLoad{}
	var ids []int64
	var five, week, observed []time.Time
	for _, m := range members {
		result[m.Platform] = service.PoolLoad{Samples: map[int64]service.PoolTokenSample{}, Usage: map[int64]service.PoolWindowUsage{}, Shared: map[int64]bool{}}
		for _, id := range m.AccountIDs {
			ids = append(ids, id)
			start5, start7, until := samples[id].WindowStarts(now)
			five = append(five, start5)
			week = append(week, start7)
			observed = append(observed, until)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	args := []any{pq.Array(ids), pq.Array(five), pq.Array(week), pq.Array(observed), now}
	scope := pg.Select(dbaccount.FieldID, dbaccount.FieldPlatform, dbaccount.FieldParentAccountID).From(pg.Table(dbaccount.Table))
	scope.SetTotal(len(args))
	dbaccount.And(dbaccount.DeletedAtIsNil(), dbaccount.Or(read...), dbaccount.Or(stats...))(scope)
	query, extraArgs := scope.Query()
	if err := scope.Err(); err != nil {
		return nil, err
	}
	rows, err := r.sql.QueryContext(ctx, `
		WITH authorized AS (`+query+`), windows AS (
			SELECT * FROM unnest($1::bigint[],$2::timestamptz[],$3::timestamptz[],$4::timestamptz[]) AS w(id,five,week,observed)
		)
		SELECT a.id,a.platform,a.parent_account_id IS NOT NULL,w.id,
			COALESCE(SUM(t) FILTER(WHERE ts >= $5::timestamptz - interval '10 minutes'),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= $5::timestamptz - interval '1 hour'),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= w.five AND ts <= w.observed),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= w.week AND ts <= w.observed),0),
			COALESCE(SUM(t) FILTER(WHERE ts > w.observed AND ts >= w.five),0),
			COALESCE(SUM(t) FILTER(WHERE ts > w.observed AND ts >= w.week),0)
		FROM authorized a
		JOIN windows own ON own.id=a.id
		LEFT JOIN authorized parent ON parent.id=a.parent_account_id AND parent.platform=a.platform AND parent.parent_account_id IS NULL
		JOIN windows w ON w.id=COALESCE(parent.id,own.id)
		LEFT JOIN LATERAL (
			SELECT created_at AS ts, input_tokens::bigint + output_tokens + cache_creation_tokens + cache_read_tokens AS t
			FROM usage_logs WHERE account_id=a.id AND created_at >= LEAST(w.five,w.week,$5::timestamptz-interval '1 hour') AND created_at <= $5
		) u ON true GROUP BY a.id,a.platform,a.parent_account_id,w.id`, append(args, extraArgs...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	seen := 0
	for rows.Next() {
		var id, ten, h int64
		var platform string
		var fiveUsed, weekUsed, after, weekAfter, owner int64
		var shared bool
		if err := rows.Scan(&id, &platform, &shared, &owner, &ten, &h, &fiveUsed, &weekUsed, &after, &weekAfter); err != nil {
			return nil, err
		}
		load, ok := result[platform]
		if !ok {
			return nil, errors.New("号池已变化")
		}
		load.Ten += ten
		load.Hour += h
		if shared {
			load.Shared[id] = true
		}
		// A shadow does not add a second quota. Charge its traffic to the
		// parent only when that parent is also in the current statistics scope.
		u := load.Usage[owner]
		u.Five += fiveUsed
		u.Week += weekUsed
		u.After += after
		u.WeekAfter += weekAfter
		load.Usage[owner] = u
		if sample, ok := samples[owner]; ok {
			sample.FiveUsed, sample.WeekUsed, sample.After = u.Five, u.Week, u.After
			load.Samples[owner] = sample
		}
		result[platform] = load
		seen++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if seen != len(ids) {
		return nil, errors.New("号池统计范围已变化")
	}
	return result, nil
}
