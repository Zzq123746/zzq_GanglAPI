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
			if json.Unmarshal(raw, &sample) == nil && sample.Valid(now) {
				samples[id] = sample
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	result := map[string]service.PoolLoad{}
	var ids []int64
	var five, week, observed []time.Time
	for _, m := range members {
		result[m.Platform] = service.PoolLoad{Samples: map[int64]service.PoolTokenSample{}}
		for _, id := range m.AccountIDs {
			ids = append(ids, id)
			start5, start7, until := now, now, now
			if sample, ok := samples[id]; ok {
				start5 = sample.FiveReset.Add(-5 * time.Hour)
				start7 = sample.WeekReset.Add(-7 * 24 * time.Hour)
				until = sample.Observed
			}
			five = append(five, start5)
			week = append(week, start7)
			observed = append(observed, until)
		}
	}
	if len(ids) == 0 {
		return result, nil
	}
	args := []any{pq.Array(ids), pq.Array(five), pq.Array(week), pq.Array(observed), now}
	scope := pg.Select(dbaccount.FieldID, dbaccount.FieldPlatform).From(pg.Table(dbaccount.Table))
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
		SELECT a.id,a.platform,
			COALESCE(SUM(t) FILTER(WHERE ts >= $5::timestamptz - interval '10 minutes'),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= $5::timestamptz - interval '1 hour'),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= w.five AND ts <= w.observed),0),
			COALESCE(SUM(t) FILTER(WHERE ts >= w.week AND ts <= w.observed),0),
			COALESCE(SUM(t) FILTER(WHERE ts > w.observed),0)
		FROM authorized a JOIN windows w ON a.id=w.id
		LEFT JOIN LATERAL (
			SELECT created_at AS ts, input_tokens::bigint + output_tokens + cache_creation_tokens + cache_read_tokens AS t
			FROM usage_logs WHERE account_id=a.id AND created_at >= LEAST(w.five,w.week,$5::timestamptz-interval '1 hour') AND created_at <= $5
		) u ON true GROUP BY a.id,a.platform`, append(args, extraArgs...)...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	seen := 0
	for rows.Next() {
		var id, ten, h int64
		var platform string
		var fiveUsed, weekUsed, after int64
		if err := rows.Scan(&id, &platform, &ten, &h, &fiveUsed, &weekUsed, &after); err != nil {
			return nil, err
		}
		load, ok := result[platform]
		if !ok {
			return nil, errors.New("号池已变化")
		}
		load.Ten += ten
		load.Hour += h
		if sample, ok := samples[id]; ok {
			sample.FiveUsed, sample.WeekUsed, sample.After = fiveUsed, weekUsed, after
			load.Samples[id] = sample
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
