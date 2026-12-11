package service

import (
	"context"
	"time"
)

// ScheduledTestPlan represents a scheduled test plan domain model.
type ScheduledTestPlan struct {
	ProtectionStartedAt *time.Time `json:"protection_started_at,omitempty"`
	ProtectionEndedAt   *time.Time `json:"protection_ended_at,omitempty"`
	ProtectionDisabled  bool       `json:"protection_disabled,omitempty"`
	OverloadManaged     bool       `json:"overload_managed,omitempty"`
	ID                  int64      `json:"id"`
	AccountID           int64      `json:"account_id"`
	ModelID             string     `json:"model_id"`
	CronExpression      string     `json:"cron_expression"`
	Enabled             bool       `json:"enabled"`
	MaxResults          int        `json:"max_results"`
	AutoRecover         bool       `json:"auto_recover"`
	LastRunAt           *time.Time `json:"last_run_at"`
	NextRunAt           *time.Time `json:"next_run_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// ScheduledTestResult represents a single test execution result.
type ScheduledTestResult struct {
	RecoveryStreak *int `json:"recovery_streak,omitempty"`
	RecoveryTarget *int `json:"recovery_target,omitempty"`
	overload503    bool
	ID             int64     `json:"id"`
	PlanID         int64     `json:"plan_id"`
	Status         string    `json:"status"`
	ResponseText   string    `json:"response_text"`
	ErrorMessage   string    `json:"error_message"`
	LatencyMs      int64     `json:"latency_ms"`
	StartedAt      time.Time `json:"started_at"`
	FinishedAt     time.Time `json:"finished_at"`
	CreatedAt      time.Time `json:"created_at"`
}

// RecoveryRound groups retained results by the actual protection window.
// An absent start denotes results whose original window is unknown.
type RecoveryRound struct {
	StartedAt *time.Time            `json:"started_at"`
	EndedAt   *time.Time            `json:"ended_at"`
	Disabled  bool                  `json:"disabled"`
	Results   []ScheduledTestResult `json:"results"`
}

// ScheduledTestPlanRepository defines the data access interface for test plans.
type ScheduledTestPlanRepository interface {
	Create(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	GetByID(ctx context.Context, id int64) (*ScheduledTestPlan, error)
	ListByAccountID(ctx context.Context, accountID int64) ([]*ScheduledTestPlan, error)
	ListDue(ctx context.Context, now time.Time) ([]*ScheduledTestPlan, error)
	Update(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	Delete(ctx context.Context, id int64) error
	ClaimDue(ctx context.Context, id int64, expected, lease time.Time) (bool, error)
	UpdateAfterRun(ctx context.Context, id int64, lease, due time.Time, lastRunAt *time.Time, nextRunAt time.Time) error
}

// ScheduledTestResultRepository defines the data access interface for test results.
type ScheduledTestResultRepository interface {
	ListRecoveryRounds(ctx context.Context, planID int64) ([]RecoveryRound, error)
	Create(ctx context.Context, result *ScheduledTestResult) (*ScheduledTestResult, error)
	ListByPlanID(ctx context.Context, planID int64, limit int) ([]*ScheduledTestResult, error)
	PruneOldResults(ctx context.Context, planID int64, keepCount int) error
}
