package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/google/uuid"
)

type QualityService struct {
	site      *SettingService
	db        *sql.DB
	tester    *AccountTestService
	slots     *ConcurrencyService
	cancel    context.CancelFunc
	refreshMu sync.Mutex
	limits    map[int64][]QualityLimit
	detector  *lmfpd.Detector
	bank      map[string]bool
	originals map[string][]byte
}

var ErrQualityGalleryDisabled = errors.New("quality gallery disabled")

// Visibility is independent of the monitoring revision, queue and model selection.
// Check it on each user request, including direct requests for previously published media.
func (s *QualityService) galleryEnabled(ctx context.Context) bool {
	if s.site == nil || s.site.settingRepo == nil {
		return false
	}
	values, err := s.site.settingRepo.GetMultiple(ctx, []string{SettingKeyQualityGalleryEnabled})
	return err == nil && values[SettingKeyQualityGalleryEnabled] == "true"
}

func (s *QualityService) SetGalleryEnabled(ctx context.Context, enabled bool) error {
	if s.site == nil || s.site.settingRepo == nil {
		return errors.New("settings unavailable")
	}
	if err := s.site.settingRepo.Set(ctx, SettingKeyQualityGalleryEnabled, strconv.FormatBool(enabled)); err != nil {
		return err
	}
	if s.site.onUpdate != nil {
		s.site.onUpdate()
	}
	return nil
}

type qualitySettings struct {
	Config   QualityConfig
	Revision int64
	Breaker  bool
	Activity string
	Requests int
}

func (s *QualityService) settings(ctx context.Context) (qualitySettings, error) {
	v := qualitySettings{Config: defaultQualityConfig()}
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT config,revision,breaker,CASE WHEN heartbeat<now()-interval '3 minutes' THEN '等待巡检' ELSE activity END,CASE WHEN budget_date=current_date THEN requests ELSE 0 END FROM quality_config WHERE id=1`).Scan(&raw, &v.Revision, &v.Breaker, &v.Activity, &v.Requests)
	if err == nil {
		err = json.Unmarshal(raw, &v.Config)
	}
	return v, err
}
func (s *QualityService) Configure(ctx context.Context, c QualityConfig, revision int64) error {
	if err := c.validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.ExecContext(ctx, `UPDATE quality_config SET config=$1,revision=revision+1,activity='配置已更新' WHERE revision=$2`, string(raw), revision)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("配置已变化，请刷新后重试")
	}
	if err = reconcileQualityOrder(ctx, tx, c); err != nil {
		return err
	}
	// On a policy change, retain existing safety holds in auto mode. A switch to
	// observe/off relinquishes automatic control; manual holds are always explicit.
	if c.Mode != "auto" {
		_, err = tx.ExecContext(ctx, `UPDATE quality_states SET data=data||'{"Blocked":false,"Reduced":false,"Bad":0,"Good":0}'::jsonb WHERE kind!='manual'`)
		if err != nil {
			return err
		}
	}
	if err = cancelQualityCycles(ctx, tx); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM quality_queue"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return s.refresh(ctx)
}

// Reclassify only the current fingerprint snapshot. Retain the original
// evidence in quality_results and leave manual holds alone.
func reconcileQualityOrder(ctx context.Context, tx *sql.Tx, c QualityConfig) error {
	rows, err := tx.QueryContext(ctx, `SELECT data FROM quality_states
 WHERE kind='fingerprint' AND data->>'Verdict' IN ('match','mismatch','uncertain') FOR UPDATE`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	now := time.Now().UTC()
	var changed []QualityState
	for rows.Next() {
		var data []byte
		var v QualityState
		if err = rows.Scan(&data); err != nil {
			return err
		}
		if err = json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.Expected == "" || v.Prediction == "" || v.Valid != 3 || v.Confidence <= 0 {
			continue
		}
		comparison := c.compareFingerprint(v.Expected, v.Prediction)
		confident := v.Confidence >= float64(c.Confidence)
		compatible := comparison == "same" || comparison == "upgrade"
		switch {
		case v.Verdict == "uncertain" && confident && compatible && !v.Blocked && v.Next.After(now):
			// A still-current low-confidence result may now pass. Keep the
			// original deadline and never count a settings save as a recovery.
			v.Verdict, v.Upgraded, v.Reason = "match", comparison == "upgrade", "按新规则匹配"
			v.Bad, v.Good = 0, 0
		case confident && comparison == "upgrade" && v.Verdict == "mismatch" && v.Next.After(now):
			v.Verdict, v.Upgraded, v.Reason = "match", true, qualityUpgradeReason
			v.Blocked, v.Wide, v.Reduced = false, false, false
			v.Bad, v.Good = 0, 0
		case v.Verdict == "match" && (!confident || !compatible):
			// Tightening a rule should request fresh evidence, not impose
			// a new automatic hold based on an old prediction.
			v.Verdict, v.Upgraded, v.Reason = "uncertain", false, "指纹规则已更改，待重新检测"
			v.Next, v.Good, v.GradeUntil = now, 0, time.Time{}
		default:
			continue
		}
		v.Threshold, v.Comparison = c.Confidence, comparison
		changed = append(changed, v)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, v := range changed {
		if err = putQualityState(ctx, tx, v); err != nil {
			return err
		}
	}
	return nil
}

func (s *QualityService) states(ctx context.Context) (map[QualityKey]QualityState, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM quality_states")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[QualityKey]QualityState{}
	for rows.Next() {
		var raw []byte
		var v QualityState
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &v); err != nil {
			return nil, err
		}
		out[v.QualityKey] = v
	}
	return out, rows.Err()
}

// QualityLimit is the administrator-facing reason behind a scheduler gate.
// Keep the requested model, not the alias and wildcard lookup keys.
type QualityLimit struct {
	Model, Kind   string
	Wide, Blocked bool
	AllModels     bool `json:",omitempty"`
}

// Limits shares the immutable snapshot built for the scheduler. Reads from
// the account table do not need to query histories, media or credentials.
func (s *QualityService) Limits() map[int64][]QualityLimit {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	return s.limits
}

func (s *QualityService) refresh(ctx context.Context) error {
	s.refreshMu.Lock()
	defer s.refreshMu.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT account_id,model,kind,data->>'Expected',data->>'Wide'='true',data->>'Blocked'='true' FROM quality_states WHERE kind IN ('manual','fingerprint') AND data->>'Blocked'='true' ORDER BY account_id,model,kind`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	g := qualityGates{}
	limits := make(map[int64][]QualityLimit)
	for rows.Next() {
		var id int64
		var model, kind, expected string
		var wide, blocked bool
		if err = rows.Scan(&id, &model, &kind, &expected, &wide, &blocked); err != nil {
			return err
		}
		limits[id] = append(limits[id], QualityLimit{Model: model, Kind: kind, Wide: wide, Blocked: blocked})
		level := 1
		if blocked {
			level = 2
		}
		if wide {
			model = "*"
		}
		k := qualityGate{id, model}
		g[k] = max(g[k], level)
		if expected != "" {
			k.model = expected
			g[k] = max(g[k], level)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = s.addAllModelHolds(ctx, g, limits); err != nil {
		return err
	}
	activeQualityGates.Store(&g)
	s.limits = limits
	return nil
}

// The scheduler and account switch use the same immutable snapshot. Do not
// write accounts.schedulable: it is the manual switch and also guards probes.
func (s *QualityService) addAllModelHolds(ctx context.Context, g qualityGates, limits map[int64][]QualityLimit) error {
	var ids []int64
	for id, holds := range limits {
		if g[qualityGate{id, "*"}] == 2 {
			continue
		}
		for _, h := range holds {
			if h.Blocked && h.Kind != qualityManual {
				ids = append(ids, id)
				break
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return err
	}
	accounts, err := s.tester.accountRepo.GetByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, a := range accounts {
		if a == nil || !settings.Config.allMonitoredBlocked(a, g) {
			continue
		}
		g[qualityGate{a.ID, "*"}] = 2
		for i, h := range limits[a.ID] {
			limits[a.ID][i].AllModels = h.Blocked
		}
	}
	return nil
}
func putQualityState(ctx context.Context, tx *sql.Tx, v QualityState) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO quality_states(account_id,model,kind,data) VALUES($1,$2,$3,$4)
 ON CONFLICT(account_id,model,kind) DO UPDATE SET data=excluded.data,changed_at=CASE WHEN quality_states.data->>'Blocked'='true' AND excluded.data->>'Blocked'='true' THEN quality_states.changed_at ELSE now() END`, v.Account, v.Model, v.Kind, string(raw))
	return err
}

type qualityWork struct{ html, video, poster []byte }

func (b *qualityBatch) record(ctx context.Context, r QualityResult, interval int, w *qualityWork) error {
	s := b.s
	r.Batch = b.id
	r.Created = time.Now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var breaker bool
	if err = tx.QueryRowContext(ctx, `SELECT breaker FROM quality_config WHERE revision=$1 FOR UPDATE`, b.Revision).Scan(&breaker); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	var id int64
	if err = tx.QueryRowContext(ctx, `INSERT INTO quality_results(batch,account_id,model,kind,data) VALUES($1,$2,$3,$4,$5) RETURNING id`, r.Batch, r.Account, r.Model, r.Kind, string(raw)).Scan(&id); err != nil {
		return err
	}
	if w != nil && len(w.html) > 0 {
		selection := "manual"
		if b.candidates[r.QualityKey] {
			selection = "pending"
		} else if len(b.candidates) > 0 {
			// A spot check sharing the batch cannot preempt a winner.
			selection = "other"
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO quality_works(id,batch,model,html,video,poster,selection) VALUES($1,$2,$3,$4,$5,$6,$7)`, id, b.id, r.Model, w.html, w.video, w.poster, selection); err != nil {
			return err
		}
	}
	// A newly queued full run must survive a concurrent scheduled probe.
	if run, ok := b.queued[r.QualityKey]; ok && r.Kind == qualityFP {
		if _, err = tx.ExecContext(ctx, "DELETE FROM quality_queue WHERE account_id=$1 AND model=$2 AND kind=$3 AND full_run=$4", r.Account, r.Model, r.Kind, run); err != nil {
			return err
		}
	}
	old := b.get(r.QualityKey)
	v := b.Config.transition(old, r, interval)
	if r.Verdict == "graded" {
		if err = tx.QueryRowContext(ctx, `SELECT avg((data->>'Score')::int) FROM quality_results WHERE account_id=$1 AND model=$2 AND kind='pelican' AND created_at>now()-$5*interval '1 hour' AND data->>'Verdict'='graded' AND data->>'Version'=$3 AND id<$4`, r.Account, r.Model, r.Version, id, qualityHistoryHours).Scan(&v.Baseline); err != nil {
			return err
		}
	}
	if v.Blocked && !old.Blocked && b.Config.Breaker > 0 && b.pool >= 5 {
		var n int
		if err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT account_id) FROM quality_states WHERE account_id<>$1 AND kind='fingerprint' AND data->>'Blocked'='true' AND changed_at>greatest(now()-interval '5 minutes',(SELECT resumed_at FROM quality_config))`, r.Account).Scan(&n); err != nil {
			return err
		}
		if (n+1)*100 > b.Config.Breaker*b.pool && !breaker {
			if _, err = tx.ExecContext(ctx, "UPDATE quality_config SET breaker=true"); err != nil {
				return err
			}
			breaker = true
		}
	}
	if breaker && !old.Blocked && (v.Blocked || v.Reduced) {
		v.Blocked = false
		v.Reduced = false
		v.Wide = false
		v.Reason = "批量保护，未停调。" + v.Reason
		if _, err = tx.ExecContext(ctx, `UPDATE quality_results SET data=jsonb_set(data,'{Reason}',to_jsonb($2::text)) WHERE id=$1`, id, v.Reason); err != nil {
			return err
		}
	}
	if err = putQualityState(ctx, tx, v); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	b.mu.Lock()
	b.states[r.QualityKey] = v
	b.mu.Unlock()
	if v.Blocked != old.Blocked || v.Reduced != old.Reduced || v.Wide != old.Wide {
		if err = s.refresh(ctx); err != nil {
			return err
		}
		// A result can remove the third healthy account. Stop the remaining
		// probes now, before a worker can start the next job or grading phase.
		if b.cancel != nil {
			if err = b.Config.checkPool(ctx, b.accounts); err != nil {
				b.cancel(err)
				return err
			}
		}
	}
	return nil
}

type QualityAction struct {
	Action, Model, Kind string
	Accounts            []int64
	ID                  int64
	Wide                bool
	All                 bool
}

func (s *QualityService) Action(ctx context.Context, a QualityAction) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var raw []byte
	if err = tx.QueryRowContext(ctx, "SELECT config FROM quality_config FOR UPDATE").Scan(&raw); err != nil {
		return err
	}
	c := defaultQualityConfig()
	if err = json.Unmarshal(raw, &c); err != nil {
		return err
	}
	var runnable map[int64]*Account
	var fullRun string
	if a.Action == "run" {
		if a.All && len(a.Accounts) > 1 {
			fullRun = uuid.NewString()
		}
		pool, e := s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
		if e != nil {
			return e
		}
		runnable = map[int64]*Account{}
		for i := range pool {
			runnable[pool[i].ID] = &pool[i]
		}
	}
	switch a.Action {
	case "run", "hold", "release":
		if len(a.Accounts) == 0 || len(a.Accounts) > 10000 {
			return errors.New("请选择账号")
		}
		if _, ok := c.model(a.Model); !ok && a.Model != "" && a.Action != "release" {
			return errors.New("请检查模型")
		}
		for _, id := range a.Accounts {
			if id < 1 {
				return errors.New("无效账号")
			}
			switch a.Action {
			case "run":
				if c.Mode == "off" || a.Kind != qualityFP && a.Kind != qualityArt && a.Kind != "" {
					return errors.New("请先开启检测并指定检测类型")
				}
				account := runnable[id]
				if account == nil || account.IsCredentialShadow() {
					continue
				}
				rule := c.rule(account)
				if rule.Disabled {
					continue
				}
				for _, m := range c.Models {
					if (len(rule.Models) > 0 && !slices.Contains(rule.Models, m.Model)) || !account.IsModelSupported(m.Model) {
						continue
					}
					if a.Model != "" && a.Model != m.Model {
						continue
					}
					for _, kind := range []string{qualityFP, qualityArt} {
						if a.Kind != "" && a.Kind != kind {
							continue
						}
						if _, err = tx.ExecContext(ctx, `INSERT INTO quality_queue(account_id,model,kind,full_run) VALUES($1,$2,$3,$4)
 ON CONFLICT(account_id,model,kind) DO UPDATE SET full_run=excluded.full_run WHERE excluded.full_run<>''`, id, m.Model, kind, fullRun); err != nil {
							return err
						}
					}
				}
			case "hold":
				if !a.Wide && a.Model == "" {
					return errors.New("请指定模型")
				}
				model := a.Model
				if a.Wide {
					model = "*"
				}
				err = putQualityState(ctx, tx, QualityState{QualityResult: QualityResult{QualityKey: QualityKey{id, model, qualityManual}, Verdict: "manual", Reason: "管理员停调", Created: time.Now()}, Wide: a.Wide, Blocked: true})
			case "release":
				_, err = tx.ExecContext(ctx, `UPDATE quality_states SET data=data||'{"Blocked":false,"Reduced":false,"Good":0,"Bad":0}'::jsonb WHERE account_id=$1 AND ($2='' OR model=$2) AND (data->>'Blocked'='true' OR data->>'Reduced'='true')`, id, a.Model)
			}
			if err != nil {
				return err
			}
		}
	case "resume":
		_, err = tx.ExecContext(ctx, "UPDATE quality_config SET breaker=false,resumed_at=now()")
	case "hide", "publish", "delete":
		var batch, model, selection string
		var valid bool
		if err = tx.QueryRowContext(ctx, `SELECT w.batch,w.model,w.selection,EXISTS(SELECT FROM quality_eligible_works e WHERE e.id=w.id) FROM quality_works w JOIN quality_results r USING(id) WHERE id=$1 AND expires_at>now() FOR UPDATE OF w`, a.ID).Scan(&batch, &model, &selection, &valid); err != nil {
			return err
		}
		switch a.Action {
		case "delete":
			_, err = tx.ExecContext(ctx, "DELETE FROM quality_works WHERE id=$1", a.ID)
		case "hide":
			_, err = tx.ExecContext(ctx, "UPDATE quality_works SET published=false WHERE id=$1", a.ID)
		case "publish":
			if selection == "pending" || selection == "other" {
				return errors.New("整轮结束后仅可展示该模型的最高分作品")
			}
			if !valid {
				return errors.New("作品缺少有效评分、视频或当前有效指纹")
			}
			if _, err = tx.ExecContext(ctx, "UPDATE quality_works SET published=false WHERE batch=$1 AND model=$2", batch, model); err == nil {
				_, err = tx.ExecContext(ctx, "UPDATE quality_works SET published=true WHERE id=$1", a.ID)
			}
		}
	case "remove_template":
		_, err = tx.ExecContext(ctx, "DELETE FROM quality_templates WHERE id=$1", a.ID)
	default:
		return fmt.Errorf("无效操作 %q", a.Action)
	}
	if err != nil {
		return err
	}
	if a.Action == "release" || a.Action == "hold" || a.Action == "resume" {
		if err = cancelQualityCycles(ctx, tx); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE quality_config SET revision=revision+1"); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return s.refresh(ctx)
}
