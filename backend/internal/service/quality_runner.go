package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

type qualityJob struct {
	a        *Account
	key      QualityKey
	model    QualityModel
	interval int
}
type qualityBatch struct {
	qualitySettings
	queued        map[QualityKey]string
	candidates    map[QualityKey]bool
	s             *QualityService
	id            string
	pool          int
	accounts      []Account
	cancel        context.CancelCauseFunc
	limits        []AccountWithConcurrency
	mu            sync.Mutex
	states        map[QualityKey]QualityState
	load          atomic.Int64
	checked       time.Time
	render, grade chan struct{}
}

// Count the whole OpenAI pool, independent of the selected tasks and due
// times. A single account can serve several models but only counts once.
const qualityMinAccounts = 3
const qualityPausePrefix = "正常可用账号 "

type qualityPoolPause int

func (n qualityPoolPause) Error() string {
	return fmt.Sprintf("%s%d 个，已暂停 Dubias 和鹈鹕测试，恢复到 %d 个后自动继续", qualityPausePrefix, n, qualityMinAccounts)
}

func (c QualityConfig) checkPool(ctx context.Context, accounts []Account) error {
	seen := make(map[int64]bool, qualityMinAccounts)
	for i := range accounts {
		a := &accounts[i]
		if seen[a.ID] {
			continue
		}
		for _, m := range c.Models {
			if qualityAvailable(ctx, a, m.Model, c) && qualityRestriction(a, m.Model) == 0 {
				seen[a.ID] = true
				if len(seen) >= qualityMinAccounts {
					return nil
				}
				break
			}
		}
	}
	return qualityPoolPause(len(seen))
}

// Long generations can outlive a quota change or a manual suspension. Use
// a fresh snapshot for the check without mutating accounts held by workers.
func (b *qualityBatch) watchPool(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			accounts, err := b.s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI)
			if err == nil {
				err = b.Config.checkPool(ctx, accounts)
			}
			if err != nil {
				b.cancel(err)
				return
			}
		}
	}
}

func startQuality(db *sql.DB, tester *AccountTestService, slots *ConcurrencyService, site *SettingService) *QualityService {
	ctx, cancel := context.WithCancel(context.Background())
	s := &QualityService{db: db, tester: tester, slots: slots, site: site, cancel: cancel}
	if err := s.refresh(ctx); err != nil {
		slog.Warn("quality gate initialization failed", "error", err)
	}
	go s.repairGallery(ctx)
	go func() {
		tick := time.NewTicker(20 * time.Second)
		defer tick.Stop()
		for {
			if err := s.tick(ctx); err != nil && ctx.Err() == nil {
				slog.Warn("quality batch", "error", err)
				s.status(ctx, "批次中断，请检查配置和服务日志")
			}
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	}()
	go func() {
		refresh := time.NewTicker(5 * time.Second)
		defer refresh.Stop()
		clean := time.NewTicker(time.Minute)
		defer clean.Stop()
		s.clean(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-refresh.C:
				_ = s.refresh(ctx)
			case <-clean.C:
				s.clean(ctx)
			}
		}
	}()
	return s
}
func (s *QualityService) clean(ctx context.Context) {
	for _, q := range []string{"DELETE FROM quality_works WHERE expires_at<=now()", "DELETE FROM quality_results WHERE created_at<now()-interval '31 days'"} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			slog.Warn("quality cleanup will retry", "error", err)
		}
	}
}
func (s *QualityService) status(ctx context.Context, msg string) {
	_, _ = s.db.ExecContext(ctx, "UPDATE quality_config SET activity=$1,heartbeat=now()", msg)
}
func (b *qualityBatch) get(k QualityKey) QualityState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.states[k]
}
func (b *qualityBatch) pressure(ctx context.Context) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Since(b.checked) < 5*time.Second {
		return int(b.load.Load())
	}
	b.checked = time.Now()
	data, err := b.s.slots.GetAccountsLoadBatchFresh(ctx, b.limits)
	rate := 100
	if err == nil {
		used, capacity := 0, 0
		for _, item := range b.limits {
			capacity += max(1, item.MaxConcurrency)
			if l := data[item.ID]; l != nil {
				used += l.CurrentConcurrency + l.WaitingCount
			}
		}
		rate = 100 * used / max(1, capacity)
	}
	b.load.Store(int64(rate))
	return rate
}
func (b *qualityBatch) jobs(ctx context.Context) ([]qualityJob, []qualityJob, error) {
	rows, err := b.s.db.QueryContext(ctx, "SELECT account_id,model,kind,full_run FROM quality_queue")
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = rows.Close() }()
	b.queued = map[QualityKey]string{}
	for rows.Next() {
		var k QualityKey
		var fullRun string
		if err = rows.Scan(&k.Account, &k.Model, &k.Kind, &fullRun); err != nil {
			return nil, nil, err
		}
		b.queued[k] = fullRun
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	var fp, art []qualityJob
	for i := range b.accounts {
		a := &b.accounts[i]
		rule := b.Config.rule(a)
		if rule.Disabled || a.IsCredentialShadow() {
			continue
		}
		if a.nativeSchedulable() {
			b.limits = append(b.limits, AccountWithConcurrency{ID: a.ID, MaxConcurrency: a.Concurrency})
		}
		for _, m := range b.Config.Models {
			if len(rule.Models) > 0 && !slices.Contains(rule.Models, m.Model) || !qualityAvailable(ctx, a, m.Model, b.Config) {
				continue
			}
			for _, kind := range []string{qualityFP, qualityArt} {
				k := QualityKey{a.ID, m.Model, kind}
				v := b.states[k]
				minutes := rule.Fingerprint
				if kind == qualityArt {
					minutes = rule.Pelican
				}
				_, force := b.queued[k]
				if !force && ((minutes == 0 && !v.Blocked) || v.Next.After(now)) {
					continue
				}
				t := qualityJob{a: a, key: k, model: m, interval: minutes}
				if kind == qualityFP {
					fp = append(fp, t)
				} else {
					art = append(art, t)
				}
			}
		}
	}
	b.pool = len(b.limits)
	return fp, art, nil
}

// Run once after all fingerprint workers have finished. Keep fingerprint
// recovery probes independent from any pelican hold, and discard rather than
// defer a manual pelican request for a known mismatched model.
func (b *qualityBatch) eligibleArt(ctx context.Context, jobs []qualityJob) ([]qualityJob, error) {
	if len(jobs) == 0 {
		return nil, nil
	}
	wide := make(map[int64]bool)
	for k, state := range b.states {
		if k.Kind == qualityFP && state.Blocked && state.Wide {
			wide[k.Account] = true
		}
	}
	ready := jobs[:0]
	for _, job := range jobs {
		k := job.key
		fp := b.states[QualityKey{k.Account, k.Model, qualityFP}]
		if !wide[k.Account] && !fp.Blocked && fp.Verdict != "mismatch" {
			ready = append(ready, job)
			continue
		}
		delete(b.candidates, k)
		if run, queued := b.queued[k]; queued {
			if _, err := b.s.db.ExecContext(ctx, `DELETE FROM quality_queue WHERE account_id=$1 AND model=$2 AND kind='pelican' AND full_run=$3
 AND EXISTS (SELECT FROM quality_config WHERE id=1 AND revision=$4)`, k.Account, k.Model, run, b.Revision); err != nil {
				return nil, err
			}
		}
	}
	return ready, nil
}

func (b *qualityBatch) run(ctx context.Context, jobs []qualityJob, n int, fn func(qualityJob) error) error {
	var wg sync.WaitGroup
	errs := make(chan error, 1)
	pending := make(chan qualityJob, len(jobs))
	for _, j := range jobs {
		pending <- j
	}
	close(pending)
	for range min(n, len(jobs)) {
		wg.Go(func() {
			defer func() {
				if recover() != nil {
					select {
					case errs <- errors.New("quality worker failed"):
					default:
					}
				}
			}()
			for j := range pending {
				if ctx.Err() != nil || len(errs) > 0 {
					return
				}
				if err := fn(j); err != nil {
					select {
					case errs <- err:
					default:
					}
					return
				}
			}
		})
	}
	wg.Wait()
	close(errs)
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return <-errs
}
func (s *QualityService) tick(ctx context.Context) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("quality task interrupted")
		}
	}()
	cfg, err := s.settings(ctx)
	if err != nil || cfg.Config.Mode == "off" {
		return err
	}
	if cfg.Requests >= cfg.Config.Limit {
		s.status(ctx, "已达每日请求上限")
		return nil
	}
	release, ok := tryAcquireDBAdvisoryLock(ctx, s.db, hashAdvisoryLockID("gangl:quality:batch"))
	if !ok {
		return nil
	}
	defer release()
	c := cfg.Config
	b := &qualityBatch{qualitySettings: cfg, s: s, id: uuid.NewString(), render: make(chan struct{}, c.Rendering), grade: make(chan struct{}, c.Grading)}
	if b.accounts, err = s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI); err != nil {
		return err
	}
	if err = c.checkPool(ctx, b.accounts); err != nil {
		s.status(ctx, err.Error())
		return nil
	}
	if b.states, err = s.states(ctx); err != nil {
		return err
	}
	fp, art, err := b.jobs(ctx)
	if err != nil {
		return err
	}
	if len(fp)+len(art) == 0 {
		if strings.HasPrefix(cfg.Activity, qualityPausePrefix) {
			s.status(ctx, "等待巡检")
		}
		return nil
	}
	rate := b.pressure(ctx)
	if rate >= c.Critical {
		s.status(ctx, "负载过高，暂停检测")
		return nil
	}
	if rate >= c.Busy {
		art = nil
		s.status(ctx, "业务繁忙，仅检测指纹")
	}
	if len(fp)+len(art) == 0 {
		return nil
	}
	if err = s.loadBank(ctx); err != nil {
		return err
	}
	parent := ctx
	ctx, b.cancel = context.WithCancelCause(parent)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b.watchPool(ctx)
	}()
	defer func() {
		b.cancel(nil)
		<-stopped
		var pause qualityPoolPause
		if errors.As(context.Cause(ctx), &pause) {
			s.status(parent, pause.Error())
			err = nil
		}
	}()
	if rate >= c.Slow {
		c.Parallel = 1
		c.Generation = 1
	}
	// Determine round membership before fingerprint rechecks can clear a
	// previous hold. A new mismatch then only disqualifies that entry.
	b.planGallery(art)
	if len(fp) > 0 {
		if rate < c.Busy {
			s.status(ctx, "Dubias 指纹检测中")
		}
		if err = b.run(ctx, fp, c.Parallel, func(t qualityJob) error {
			return b.record(ctx, b.fingerprint(ctx, t), t.interval, nil)
		}); err != nil {
			return err
		}
	}
	if art, err = b.eligibleArt(ctx, art); err != nil {
		return err
	}
	if len(art) > 0 && b.pressure(ctx) < c.Busy {
		graders := b.graderPool(ctx)
		s.status(ctx, "鹈鹕动画生成与评分中")
		if err = b.run(ctx, art, c.Generation, func(t qualityJob) error {
			return b.makeArt(ctx, t, graders)
		}); err != nil {
			return err
		}
		if err = b.finishGallery(ctx, art); err != nil {
			return err
		}
		if len(graders) == 0 || len(graders) == 1 && !slices.ContainsFunc(art, func(t qualityJob) bool { return t.key.Account != graders[0].account }) {
			s.status(ctx, "等待其他账号通过 Dubias 指纹检测")
			return nil
		}
	}
	s.status(ctx, "本轮已完成")
	return nil
}
