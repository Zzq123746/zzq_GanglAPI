package service

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
)

const scheduledTestDefaultMaxWorkers = 10

const (
	scheduledTestRunnerLeaderLockKey = "scheduled_test:runner"
	// Bounded above runDuePlans' 5-minute context so a crashed holder expires cleanly.
	scheduledTestRunnerLeaderLockTTL = 6 * time.Minute
)

// ScheduledTestRunnerService periodically scans due test plans and executes them.
type ScheduledTestRunnerService struct {
	probes         *OverloadProbeService
	planRepo       ScheduledTestPlanRepository
	scheduledSvc   *ScheduledTestService
	accountTestSvc *AccountTestService
	rateLimitSvc   *RateLimitService
	cfg            *config.Config

	lockCache  LeaderLockCache
	db         *sql.DB
	instanceID string
	workers    chan struct{}
	cron       *cron.Cron
	startOnce  sync.Once
	stopOnce   sync.Once
}

// NewScheduledTestRunnerService creates a new runner.
func NewScheduledTestRunnerService(
	planRepo ScheduledTestPlanRepository,
	scheduledSvc *ScheduledTestService,
	accountTestSvc *AccountTestService,
	rateLimitSvc *RateLimitService,
	cfg *config.Config,
) *ScheduledTestRunnerService {
	return &ScheduledTestRunnerService{
		planRepo:       planRepo,
		scheduledSvc:   scheduledSvc,
		accountTestSvc: accountTestSvc,
		rateLimitSvc:   rateLimitSvc,
		cfg:            cfg,
		instanceID:     uuid.NewString(),
		workers:        make(chan struct{}, scheduledTestDefaultMaxWorkers),
	}
}

// SetLeaderLock injects cross-instance mutual exclusion so blue/green workers
// or multi-replica deployments never execute the same due test plan twice.
func (s *ScheduledTestRunnerService) SetLeaderLock(lockCache LeaderLockCache, db *sql.DB) {
	if s == nil {
		return
	}
	s.lockCache = lockCache
	s.db = db
}

// Start checks due times every second, including recovery relative to a pause.
func (s *ScheduledTestRunnerService) Start() {
	if s == nil {
		return
	}
	s.startOnce.Do(func() {
		loc := time.Local
		if s.cfg != nil {
			if parsed, err := time.LoadLocation(s.cfg.Timezone); err == nil && parsed != nil {
				loc = parsed
			}
		}

		c := cron.New(cron.WithParser(scheduledTestCronParser), cron.WithLocation(loc))
		c.Schedule(cron.Every(time.Second), cron.FuncJob(s.runDuePlans))
		if s.probes != nil && s.accountTestSvc != nil {
			c.Schedule(cron.Every(5*time.Second), cron.FuncJob(s.recheckProtected))
		}
		s.cron = c
		s.cron.Start()
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] started (tick=every second)")
	})
}

// Stop gracefully shuts down the cron scheduler.
func (s *ScheduledTestRunnerService) Stop() {
	if s == nil {
		return
	}
	s.stopOnce.Do(func() {
		if s.probes != nil && s.probes.Quality != nil {
			s.probes.Quality.cancel()
		}
		if s.cron != nil {
			ctx := s.cron.Stop()
			select {
			case <-ctx.Done():
			case <-time.After(3 * time.Second):
				logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] cron stop timed out")
			}
		}
	})
}

func (s *ScheduledTestRunnerService) runDuePlans() {
	if len(s.workers) == cap(s.workers) {
		return
	}
	lockCtx, lockCancel := context.WithTimeout(context.Background(), 2*time.Second)
	release, ok := tryAcquireSingletonLeaderLock(lockCtx, s.lockCache, s.db, scheduledTestRunnerLeaderLockKey, s.instanceID, scheduledTestRunnerLeaderLockTTL)
	lockCancel()
	if !ok {
		return
	}
	defer release()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	now := time.Now()
	plans, err := s.planRepo.ListDue(ctx, now)
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] ListDue error: %v", err)
		return
	}
	if len(plans) == 0 {
		return
	}

	logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] found %d due plans", len(plans))

	var wg sync.WaitGroup

dispatch:
	for _, plan := range plans {
		select {
		case s.workers <- struct{}{}:
		default:
			break dispatch
		}
		wg.Add(1)
		go func(p *ScheduledTestPlan) {
			defer wg.Done()
			defer func() { <-s.workers }()
			s.runOnePlan(ctx, p)
		}(plan)
	}

	wg.Wait()
}

func (s *ScheduledTestRunnerService) runOnePlan(ctx context.Context, plan *ScheduledTestPlan) {
	if plan.NextRunAt == nil {
		return
	}
	lease := time.Now().Add(6 * time.Minute)
	claimed, err := s.planRepo.ClaimDue(ctx, plan.ID, *plan.NextRunAt, lease)
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "plan %d claim: %v", plan.ID, err)
		return
	}
	if !claimed {
		return
	}
	var account *Account
	if s.probes != nil {
		var run bool
		account, run, err = s.probes.canRunScheduled(ctx, plan)
		if err != nil {
			logger.LegacyPrintf("service.scheduled_test_runner", "plan %d eligibility: %v", plan.ID, err)
			return
		}
		if !run {
			s.finishPlan(ctx, plan, lease, nil)
			return
		}
	}
	result, err := s.accountTestSvc.RunTestBackground(ctx, plan.AccountID, plan.ModelID)
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d RunTestBackground error: %v", plan.ID, err)
		return
	}

	if err := s.scheduledSvc.SaveResult(ctx, plan.ID, plan.MaxResults, result); err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d SaveResult error: %v", plan.ID, err)
	}

	// Auto-recover account if test succeeded and auto_recover is enabled.
	// For paused accounts SaveResult advances recovery in the result transaction.
	if overloadProbeAccount(account) && account.OverloadProbeState != "paused" && (result.overload503 || result.Status == "success" && account.OverloadProbeState != "") {
		s.probes.observe(ctx, account.ID, plan.ModelID, result.StartedAt, result.overload503)
	}
	if result.Status == "success" && plan.AutoRecover && !plan.OverloadManaged && (account == nil || account.OverloadProbeState == "") {
		s.tryRecoverAccount(ctx, plan.AccountID, plan.ID)
	}

	s.finishPlan(ctx, plan, lease, &result.FinishedAt)
}

func (s *ScheduledTestRunnerService) finishPlan(ctx context.Context, plan *ScheduledTestPlan, lease time.Time, finishedAt *time.Time) {
	nextRun, err := computeNextRun(plan.CronExpression, time.Now())
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d computeNextRun error: %v", plan.ID, err)
		return
	}

	if err := s.planRepo.UpdateAfterRun(ctx, plan.ID, lease, *plan.NextRunAt, finishedAt, nextRun); err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d UpdateAfterRun error: %v", plan.ID, err)
	}
}

// tryRecoverAccount attempts to recover an account from recoverable runtime state.
func (s *ScheduledTestRunnerService) tryRecoverAccount(ctx context.Context, accountID int64, planID int64) {
	if s.rateLimitSvc == nil {
		return
	}

	recovery, err := s.rateLimitSvc.RecoverAccountAfterSuccessfulTest(ctx, accountID)
	if err != nil {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d auto-recover failed: %v", planID, err)
		return
	}
	if recovery == nil {
		return
	}

	if recovery.ClearedError {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d auto-recover: account=%d recovered from error status", planID, accountID)
	}
	if recovery.ClearedRateLimit {
		logger.LegacyPrintf("service.scheduled_test_runner", "[ScheduledTestRunner] plan=%d auto-recover: account=%d cleared rate-limit/runtime state", planID, accountID)
	}
}
