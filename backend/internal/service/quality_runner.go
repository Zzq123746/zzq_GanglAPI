package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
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
	due      time.Time
	retry    bool
}
type qualityBatch struct {
	qualitySettings
	queued     map[QualityKey]string
	candidates map[QualityKey]bool
	s          *QualityService
	id         string
	pool       int
	accounts   []Account
	cancel     context.CancelCauseFunc
	limits     []AccountWithConcurrency
	mu         sync.Mutex
	states     map[QualityKey]QualityState
	load       atomic.Int64
	checked    time.Time

	refs []qualityReference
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
func (b *qualityBatch) watchPool(ctx context.Context, lane string) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if hostResources.pauseQuality(lane) {
				b.cancel(errVPSDiskPause)
				return
			}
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
	if dir := os.Getenv("GANGL_UPDATER_DIR"); dir != "" {
		hostResources.refresh(dir, time.Now())
		go func() {
			timer := time.NewTicker(5 * time.Second)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-timer.C:
					hostResources.refresh(dir, now)
				}
			}
		}()
	}
	go s.repairGallery(ctx)
	// Separate loops and database locks: a renderer (or its judge) cannot
	// hold up a fingerprint recovery, even across multiple replicas.
	for _, lane := range []string{qualityFP, qualityArt} {
		go func() {
			ticker := time.NewTicker(20 * time.Second)
			defer ticker.Stop()
			for {
				if err := s.tick(ctx, lane); err != nil && ctx.Err() == nil {
					slog.Warn("quality batch", "kind", lane, "error", err)
					s.status(ctx, map[string]string{qualityFP: "指纹巡检中断", qualityArt: "鹈鹕任务中断"}[lane]+"，请检查配置和服务日志")
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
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

var errVPSDiskPause = errors.New("VPS disk protection")

const qualityHistoryHours = 72

func (s *QualityService) clean(ctx context.Context) {
	var failure error
	defer func() { retentionChecks.quality.Store(retentionResult(qualityHistoryHours/24, failure)) }()
	// A scheduled slot may span a week. Keep the slot key until it can no
	// longer be claimed again, but discard the roster after the cycle closes.
	for _, q := range []string{
		"DELETE FROM quality_works WHERE expires_at<=now()",
		"DELETE FROM quality_cycles WHERE closed_at<now()-interval '8 days'",
		"UPDATE quality_cycles SET roster='[]' WHERE closed_at IS NOT NULL AND roster<>'[]'::jsonb",
	} {
		if _, err := s.db.ExecContext(ctx, q); err != nil {
			failure = err
			slog.Warn("quality cleanup will retry", "error", err)
		}
	}
	// An interrupted round still needs its completed account/model pairs
	// to avoid running them twice. Strip the payload until the round closes.
	const pending = `r.kind='pelican' AND EXISTS (
 SELECT FROM quality_cycles c WHERE c.id=r.batch AND c.closed_at IS NULL)`
	for _, q := range []string{
		`UPDATE quality_results r SET data='{}' WHERE created_at<=now()-$1*interval '1 hour' AND data<>'{}'::jsonb AND ` + pending,
		`DELETE FROM quality_results r WHERE created_at<=now()-$1*interval '1 hour' AND NOT (` + pending + `)`,
	} {
		if _, err := s.db.ExecContext(ctx, q, qualityHistoryHours); err != nil {
			failure = err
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
func (b *qualityBatch) jobs(ctx context.Context) ([]qualityJob, error) {
	rows, err := b.s.db.QueryContext(ctx, "SELECT account_id,model,kind,full_run FROM quality_queue")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	b.queued = map[QualityKey]string{}
	for rows.Next() {
		var k QualityKey
		var fullRun string
		if err = rows.Scan(&k.Account, &k.Model, &k.Kind, &fullRun); err != nil {
			return nil, err
		}
		b.queued[k] = fullRun
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Read the queue before the evidence. A full-run fingerprint removes
	// its ticket and replaces the snapshot together in one transaction.
	if b.states, err = b.s.states(ctx); err != nil {
		return nil, err
	}

	now := time.Now()
	var jobs []qualityJob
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
			k := QualityKey{a.ID, m.Model, qualityFP}
			v := b.states[k]
			_, force := b.queued[k]
			if !force && ((rule.Fingerprint == 0 && !v.Blocked) || v.Next.After(now)) {
				continue
			}
			due := v.Next
			if force || due.IsZero() {
				due = now
			}
			jobs = append(jobs, qualityJob{a: a, key: k, model: m, interval: rule.Fingerprint, due: due, retry: v.needsRecheck()})
		}
	}
	b.pool = len(b.limits)
	sortProbes(jobs)
	return jobs, nil
}

func (s QualityState) needsRecheck() bool {
	return s.Blocked || s.Verdict == "uncertain" || s.Verdict == "mismatch" || s.Verdict == "error"
}

func sortProbes(jobs []qualityJob) {
	slices.SortStableFunc(jobs, func(a, b qualityJob) int {
		if a.retry != b.retry {
			if a.retry {
				return -1
			}
			return 1
		}
		if order := a.due.Compare(b.due); order != 0 {
			return order
		}
		return cmp.Compare(a.key.Account, b.key.Account)
	})
}

func (s *QualityService) tick(ctx context.Context, lane string) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("quality task interrupted")
		}
	}()
	if hostResources.pauseQuality(lane) {
		return nil
	}
	cfg, err := s.settings(ctx)
	if err != nil || cfg.Config.Mode == "off" {
		return err
	}
	if cfg.Requests >= cfg.Config.Limit {
		s.status(ctx, "已达每日请求上限")
		return nil
	}
	release, ok := tryAcquireDBAdvisoryLock(ctx, s.db, hashAdvisoryLockID("gangl:quality:batch:"+lane))
	if !ok {
		return nil
	}
	defer release()
	c := cfg.Config
	b := &qualityBatch{qualitySettings: cfg, s: s, id: uuid.NewString()}
	if b.accounts, err = s.tester.accountRepo.ListByPlatform(ctx, PlatformOpenAI); err != nil {
		return err
	}
	if err = c.checkPool(ctx, b.accounts); err != nil {
		s.status(ctx, err.Error())
		return nil
	}
	fp, err := b.jobs(ctx)
	if err != nil {
		return err
	}
	if lane == qualityFP && len(fp) == 0 {
		if strings.HasPrefix(cfg.Activity, qualityPausePrefix) || strings.HasPrefix(cfg.Activity, "负载过高") {
			s.status(ctx, "等待巡检")
		}
		return nil
	}
	var cycle *qualityCycle
	if lane == qualityArt {
		cycle, err = b.nextCycle(ctx)
		if err != nil || cycle == nil {
			return err
		}
	}
	rate := b.pressure(ctx)
	if rate >= c.Critical {
		s.status(ctx, "负载过高，暂停检测")
		return nil
	}
	if lane == qualityArt && rate >= c.Busy {
		s.status(ctx, "业务繁忙，仅检测指纹")
		return nil
	}
	parent := ctx
	ctx, b.cancel = context.WithCancelCause(parent)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		b.watchPool(ctx, lane)
	}()
	defer func() {
		b.cancel(nil)
		<-stopped
		if errors.Is(context.Cause(ctx), errVPSDiskPause) {
			err = nil
			return
		}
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

	if lane == qualityFP {
		if err = s.loadBank(ctx); err != nil {
			return err
		}
		s.status(ctx, "Dubias 指纹检测中")
		if err = b.probeQueue(ctx, fp, c.Parallel); err != nil {
			return err
		}
		s.status(ctx, "本轮指纹已完成")
		return nil
	}
	jobs, waiting, err := b.cycleJobs(ctx, cycle, fp)
	if err != nil {
		return err
	}
	if len(jobs) > 0 {
		s.status(ctx, "鹈鹕动画生成与评分中")
		if err = b.makeWorks(ctx, jobs, c.Generation); err != nil {
			return err
		}
	}
	if waiting {
		s.status(ctx, "本轮等待到期任务或指纹结果")
		return nil
	}
	if err = b.finishGallery(ctx, cycle); err != nil {
		return err
	}
	s.status(ctx, "本轮鹈鹕已完成")
	return nil
}

// Reserve capacity for due recoveries before new periodic work. Revisit
// deadlines while workers are busy, without preempting a running request.
func (b *qualityBatch) probeQueue(ctx context.Context, jobs []qualityJob, limit int) error {
	if _, err := b.s.db.ExecContext(ctx, "DELETE FROM quality_probe_progress"); err != nil {
		return err
	}
	type completion struct {
		key QualityKey
		err error
	}
	done := make(chan completion, limit)
	active := map[int64]bool{}
	known := map[QualityKey]bool{}
	for _, j := range jobs {
		known[j.key] = true
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for len(jobs) > 0 || len(active) > 0 {
		for len(active) < limit {
			// Serialise probes for two models of a single account so
			// they cannot exhaust each other's account slot.
			i := slices.IndexFunc(jobs, func(j qualityJob) bool { return !active[j.key.Account] })
			if i < 0 {
				break
			}
			j := jobs[i]
			jobs = slices.Delete(jobs, i, i+1)
			active[j.key.Account] = true
			wg.Go(func() {
				var e error
				defer func() {
					if recover() != nil {
						e = errors.New("指纹任务中断")
					}
					done <- completion{j.key, e}
				}()
				e = b.probeOne(ctx, j)
			})
		}
		select {
		case <-ctx.Done():
			return context.Cause(ctx)
		case c := <-done:
			if c.err != nil {
				return c.err
			}
			delete(active, c.key.Account)
			delete(known, c.key)
		case now := <-ticker.C:
			// The fingerprint leader owns these states; settings changes
			// invalidate its revision at the budget and commit boundaries.
			for i := range b.accounts {
				a := &b.accounts[i]
				rule := b.Config.rule(a)
				if rule.Disabled || a.IsCredentialShadow() {
					continue
				}
				for _, m := range b.Config.Models {
					k := QualityKey{a.ID, m.Model, qualityFP}
					if known[k] || len(rule.Models) > 0 && !slices.Contains(rule.Models, m.Model) {
						continue
					}
					v := b.get(k)
					if !v.needsRecheck() || v.Next.After(now) || rule.Fingerprint == 0 && !v.Blocked || !qualityAvailable(ctx, a, m.Model, b.Config) {
						continue
					}
					jobs = append(jobs, qualityJob{a: a, key: k, model: m, interval: rule.Fingerprint, due: v.Next, retry: true})
					known[k] = true
				}
			}
			sortProbes(jobs)
		}
	}
	return nil
}

func (b *qualityBatch) probeOne(ctx context.Context, j qualityJob) error {
	started := time.Now().UTC()
	if _, err := b.s.db.ExecContext(ctx, "INSERT INTO quality_probe_progress(account_id,model,started_at) VALUES($1,$2,$3)", j.key.Account, j.key.Model, started); err != nil {
		return err
	}
	defer func() {
		_, _ = b.s.db.ExecContext(ctx, "DELETE FROM quality_probe_progress WHERE account_id=$1 AND model=$2", j.key.Account, j.key.Model)
	}()
	result := b.fingerprint(ctx, j)
	result.Planned, result.Started = j.due, started
	return b.record(ctx, result, j.interval, nil)
}
