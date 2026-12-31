package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

type qualityAccount struct {
	ID        int64
	Name      string
	Groups    []int64
	Available bool
	Remaining int
}
type qualityEntry struct {
	QualityResult
	Selection                 string
	ID                        int64
	HasWork, Video, Published bool
	NativePlayback            bool
}
type qualityPoint struct {
	Day                                      time.Time
	Total, Matched, Mismatch, Graded, Broken int
	Average                                  float64
}
type qualityProgress struct {
	Batch, Origin                       string
	Planned, Completed, Graded, Skipped int
	Opened                              time.Time
}
type QualityDashboard struct {
	Cycle          *qualityProgress
	GalleryEnabled bool
	BankModels     []string
	qualitySettings
	Accounts     []qualityAccount
	Groups       map[int64]string
	States       []QualityState
	Templates    []QualityTemplate
	History      []qualityEntry
	Trend        []qualityPoint
	Queue, Bytes int64
}

func (s *QualityService) Dashboard(ctx context.Context, days int, account, before int64, model, kind string) (QualityDashboard, error) {
	out := QualityDashboard{GalleryEnabled: s.galleryEnabled(ctx), Accounts: []qualityAccount{}, Groups: map[int64]string{}, States: []QualityState{}, Templates: []QualityTemplate{}, History: []qualityEntry{}, Trend: []qualityPoint{}}
	// Keep the dashboard available if the reference bank is temporarily unavailable.
	out.BankModels, _ = qualityBankModels()
	var err error
	if out.qualitySettings, err = s.settings(ctx); err != nil {
		return out, err
	}
	accounts, err := s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
	if err != nil {
		return out, err
	}
	for i := range accounts {
		a := &accounts[i]
		if a.IsCredentialShadow() || (!a.IsOpenAIOAuthLike() && !a.IsOpenAIApiKey()) {
			continue
		}
		v := qualityAccount{ID: a.ID, Name: a.Name, Groups: a.GroupIDs, Available: a.nativeSchedulable(), Remaining: -1}
		for _, w := range []string{"5h", "7d"} {
			if used, ok := resolveOpenAIQuotaUtilization(a.Extra, w, time.Now()); ok {
				n := max(0, 100-int(used*100))
				if v.Remaining < 0 || n < v.Remaining {
					v.Remaining = n
				}
			}
		}
		out.Accounts = append(out.Accounts, v)
		for _, g := range a.Groups {
			if g != nil {
				out.Groups[g.ID] = g.Name
			}
		}
	}
	states, err := s.states(ctx)
	if err != nil {
		return out, err
	}
	if out.Config.Mode != "off" {
		if hostResources.paused() {
			out.Activity = "磁盘保护中，指纹和鹈鹕检测已暂停"
		} else if hostResources.pauseQuality(qualityArt) {
			out.Activity = "磁盘保护中，暂停鹈鹕检测，指纹检测照常运行"
		}
	}
	if err = s.dashboardProgress(ctx, &out, accounts, states); err != nil {
		return out, err
	}
	if err = s.db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM quality_queue),coalesce(sum(octet_length(html)+coalesce(octet_length(video),0)+coalesce(octet_length(poster),0)),0) FROM quality_works`).Scan(&out.Queue, &out.Bytes); err != nil {
		return out, err
	}
	for i, g := range qualityGrades {
		out.Templates = append(out.Templates, QualityTemplate{ID: -int64(i + 1), Grade: g, Title: "原始基准"})
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id,grade,title FROM quality_templates ORDER BY id")
	if err != nil {
		return out, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v QualityTemplate
		if err = rows.Scan(&v.ID, &v.Grade, &v.Title); err != nil {
			return out, err
		}
		out.Templates = append(out.Templates, v)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	// Older clients can still request seven or thirty days.
	days = min(max(1, days), qualityHistoryHours/24)
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	const where = ` WHERE r.created_at>=$1 AND ($2::bigint=0 OR r.account_id=$2) AND ($3='' OR r.model=$3) AND ($4='' OR kind=$4)`
	records, err := s.db.QueryContext(ctx, `SELECT r.id,data,w.id IS NOT NULL,video IS NOT NULL,coalesce(w.published,false) AND e.id IS NOT NULL,coalesce(w.native_playback,false),CASE WHEN w.published AND e.id IS NULL THEN 'ineligible' ELSE coalesce(w.selection,'') END FROM quality_results r LEFT JOIN quality_works w ON r.id=w.id AND w.expires_at>now() LEFT JOIN quality_eligible_works e ON e.id=r.id`+where+` AND ($5::bigint=0 OR r.id<$5) ORDER BY r.id DESC LIMIT 100`, since, account, model, kind, before)
	if err != nil {
		return out, err
	}
	defer func() { _ = records.Close() }()
	for records.Next() {
		var v qualityEntry
		var data []byte
		if err = records.Scan(&v.ID, &data, &v.HasWork, &v.Video, &v.Published, &v.NativePlayback, &v.Selection); err != nil {
			return out, err
		}
		if err = json.Unmarshal(data, &v.QualityResult); err != nil {
			return out, err
		}
		out.History = append(out.History, v)
	}
	if err = records.Err(); err != nil {
		return out, err
	}
	trend, err := s.db.QueryContext(ctx, `SELECT date_trunc('hour',created_at),count(*),count(*) FILTER(WHERE data->>'Verdict'='match'),
 count(*) FILTER(WHERE data->>'Verdict'='mismatch'),count(*) FILTER(WHERE data->>'Verdict'='graded'),
 count(*) FILTER(WHERE data->>'Verdict'='graded' AND (data->>'Score')::int<40),
 coalesce(avg((data->>'Score')::int) FILTER(WHERE data->>'Verdict'='graded'),0)
 FROM quality_results r`+where+" GROUP BY 1 ORDER BY 1", since, account, model, kind)
	if err != nil {
		return out, err
	}
	defer func() { _ = trend.Close() }()
	for trend.Next() {
		var v qualityPoint
		if err = trend.Scan(&v.Day, &v.Total, &v.Matched, &v.Mismatch, &v.Graded, &v.Broken, &v.Average); err != nil {
			return out, err
		}
		out.Trend = append(out.Trend, v)
	}
	return out, trend.Err()
}

type qualityCard struct {
	ID             int64
	Created        time.Time
	NativePlayback bool
}
type QualityRow struct {
	Name  string
	Works []qualityCard
}

func (s *QualityService) Gallery(ctx context.Context) ([]QualityRow, error) {
	if !s.galleryEnabled(ctx) {
		return nil, ErrQualityGalleryDisabled
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return nil, err
	}
	out := []QualityRow{}
	rows, err := s.db.QueryContext(ctx, `SELECT model,id,expires_at-interval '48 hours',native_playback FROM (
 SELECT *,row_number() OVER(PARTITION BY model ORDER BY expires_at DESC,id DESC) AS pos FROM
 (SELECT model,id,expires_at,native_playback FROM quality_eligible_works WHERE published) live
 ) ranked WHERE pos<=10 ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cards := map[string][]qualityCard{}
	for rows.Next() {
		var model string
		var v qualityCard
		if err = rows.Scan(&model, &v.ID, &v.Created, &v.NativePlayback); err != nil {
			return nil, err
		}
		cards[model] = append(cards[model], v)
	}
	for _, m := range cfg.Config.Models {
		if !m.Public || len(cards[m.Model]) == 0 {
			continue
		}
		name := m.Label
		if name == "" {
			name = m.Model
		}
		out = append(out, QualityRow{Name: name, Works: cards[m.Model]})
	}
	return out, rows.Err()
}

func (s *QualityService) dashboardProgress(ctx context.Context, out *QualityDashboard, accounts []Account, states map[QualityKey]QualityState) error {
	var p qualityProgress
	err := s.db.QueryRowContext(ctx, `SELECT c.id,c.origin,c.opened_at,jsonb_array_length(c.roster),count(r.id),
 count(*) FILTER (WHERE r.data->>'Verdict'='graded'),count(*) FILTER (WHERE r.data->>'Verdict'='skipped')
 FROM quality_cycles c LEFT JOIN quality_results r ON r.batch=c.id AND r.kind='pelican'
 WHERE c.closed_at IS NULL AND c.revision=$1 GROUP BY c.id ORDER BY c.opened_at LIMIT 1`, out.Revision).Scan(&p.Batch, &p.Origin, &p.Opened, &p.Planned, &p.Completed, &p.Graded, &p.Skipped)
	if err == nil {
		out.Cycle = &p
	} else if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT account_id,model,started_at FROM quality_probe_progress WHERE started_at>now()-interval '95 minutes'`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	running := map[QualityKey]time.Time{}
	for rows.Next() {
		k := QualityKey{Kind: qualityFP}
		var at time.Time
		if err = rows.Scan(&k.Account, &k.Model, &at); err != nil {
			return err
		}
		running[k] = at
		if _, ok := states[k]; !ok {
			states[k] = QualityState{QualityResult: QualityResult{QualityKey: k}}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	byID := map[int64]*Account{}
	for i := range accounts {
		byID[accounts[i].ID] = &accounts[i]
	}
	pool := out.Config.checkPool(ctx, accounts)
	now := time.Now()
	for k, v := range states {
		a := byID[k.Account]
		if k.Kind == qualityFP && a != nil {
			rule := out.Config.rule(a)
			switch {
			case out.Config.Mode == "off" || rule.Disabled:
				v.Delay = "监测已关闭"
			case hostResources.paused():
				v.Delay = "磁盘保护中，等待空间恢复"
			case running[k].After(v.Created):
				v.Delay = "正在采样"
				v.ProbingSince = running[k]
			case rule.Fingerprint == 0 && !v.Blocked:
				v.Delay = "仅手动检测"
			case v.Next.After(now):
			case out.Requests >= out.Config.Limit:
				v.Delay = "当日请求预算已用完"
			case pool != nil:
				v.Delay = pool.Error()
			case !a.nativeSchedulable():
				v.Delay = "账号不可用或冷却中"
			case !a.IsModelSupported(k.Model):
				v.Delay = "账号不支持该模型"
			case a.isModelRateLimitedWithContext(ctx, k.Model):
				v.Delay = "模型限流中"
			case !qualityAvailable(ctx, a, k.Model, out.Config):
				v.Delay = "额度受限或已达预留额度"
			case strings.HasPrefix(out.Activity, "负载过高"):
				v.Delay = out.Activity
			default:
				v.Delay = "已到期，等待指纹巡检或空闲位置"
			}
		}
		out.States = append(out.States, v)
	}
	return nil
}
