package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/lib/pq"
)

type OverloadProbeSettings struct {
	Enabled           bool   `json:"enabled"`
	RecoverySuccesses int    `json:"recovery_successes"`
	RecoveryCron      string `json:"recovery_cron"`
}

// The singleton settings row serializes pause decisions across gateway replicas.
// The manual scheduling switch and ordinary rate-limit fields are never changed.
type overloadProbeFlag struct {
	enabled bool
	expires time.Time
}

type OverloadProbeService struct {
	Quality  *QualityService
	flag     atomic.Pointer[overloadProbeFlag]
	db       *sql.DB
	accounts AccountRepository
	settings *SettingService
}

func NewOverloadProbeService(db *sql.DB, accounts AccountRepository, settings *SettingService) *OverloadProbeService {
	return &OverloadProbeService{db: db, accounts: accounts, settings: settings}
}

func (s *OverloadProbeService) Settings(ctx context.Context) (v OverloadProbeSettings, err error) {
	err = s.db.QueryRowContext(ctx, "SELECT enabled,recovery_cron,recovery_successes FROM overload_probe_settings WHERE singleton").Scan(&v.Enabled, &v.RecoveryCron, &v.RecoverySuccesses)
	return
}

func (s *OverloadProbeService) Configure(ctx context.Context, v OverloadProbeSettings) error {
	if v.RecoverySuccesses < 0 || v.RecoverySuccesses > 100 {
		return errors.New("recovery successes must be between 1 and 100")
	}
	v.RecoveryCron = strings.TrimSpace(v.RecoveryCron)
	next, err := computeNextRun(v.RecoveryCron, time.Now())
	if err != nil || next.IsZero() || len(v.RecoveryCron) > 100 {
		return errors.New("invalid recovery cron")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var old OverloadProbeSettings
	if err = tx.QueryRowContext(ctx, "SELECT enabled,recovery_cron FROM overload_probe_settings WHERE singleton FOR UPDATE").Scan(&old.Enabled, &old.RecoveryCron); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE overload_probe_settings SET enabled=$1,recovery_cron=$2,recovery_successes=COALESCE(NULLIF($3::integer,0),recovery_successes),changed_at=CASE WHEN enabled<>$1 THEN clock_timestamp() ELSE changed_at END`, v.Enabled, v.RecoveryCron, v.RecoverySuccesses); err != nil {
		return err
	}
	if old.RecoveryCron != v.RecoveryCron {
		_, err = tx.ExecContext(ctx, `UPDATE scheduled_test_plans SET cron_expression=$1::text,next_run_at=overload_next_recovery($1,protection_started_at,protection_ended_at,now(),$2),updated_at=now() WHERE overload_managed AND NOT overload_custom_cron`, v.RecoveryCron, next)
		if err != nil {
			return err
		}
	}
	if !v.Enabled {
		_, err = tx.ExecContext(ctx, `WITH cleared AS (UPDATE accounts SET overload_probe_state='',overload_probe_model=NULL,overload_recheck_at=NULL,overload_probe_since=clock_timestamp() WHERE overload_probe_state<>'' RETURNING id)
            INSERT INTO scheduler_outbox(event_type,account_id) SELECT $1,id FROM cleared`, SchedulerOutboxEventAccountChanged)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM overload_recovery_tests"); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.rememberEnabled(v.Enabled)
	return nil
}

// Cache only the hot-path gate. The DB transaction always rechecks the toggle.
func (s *OverloadProbeService) rememberEnabled(enabled bool) {
	s.flag.Store(&overloadProbeFlag{enabled: enabled, expires: time.Now().Add(time.Second)})
}
func (s *OverloadProbeService) enabled(ctx context.Context) bool {
	if v := s.flag.Load(); v != nil && time.Now().Before(v.expires) {
		return v.enabled
	}
	cfg, err := s.Settings(ctx)
	if err != nil {
		return false
	}
	s.rememberEnabled(cfg.Enabled)
	return cfg.Enabled
}

func overloadProbeAccount(a *Account) bool {
	return a != nil && a.IsOpenAIOAuth() && !a.IsCredentialShadow()
}

// ObserveAttempt is called once per concrete account per incoming request,
// including failures recovered later on a different account.
func (s *OverloadProbeService) ObserveAttempt(ctx context.Context, a *Account, model string, started time.Time, result *OpenAIForwardResult, forwardErr error) bool {
	if s == nil || !overloadProbeAccount(a) {
		return false
	}
	var fail *UpstreamFailoverError
	overloaded := errors.As(forwardErr, &fail) && fail.StatusCode == http.StatusServiceUnavailable && isOpenAIRequestScopedCapacityShed("", fail.ResponseBody)
	success := forwardErr == nil && result != nil && !result.ClientDisconnect && result.SucceededForScheduling()
	if !overloaded && !success {
		return false
	}
	s.observe(ctx, a.ID, model, started, overloaded)
	return true
}

func (s *OverloadProbeService) observe(ctx context.Context, id int64, model string, started time.Time, overload bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if !s.enabled(ctx) {
		return
	}
	if err := s.transition(ctx, id, model, started, overload); err != nil && !errors.Is(err, sql.ErrNoRows) {
		slog.Warn("overload probe transition failed", "account_id", id, "error", err)
	}
}

func nextOverloadState(state string, overload, hasPeer bool) string {
	switch state {
	case "pending", "protected":
		if !overload {
			return ""
		}
		if hasPeer {
			return "paused"
		}
		return "protected"
	case "":
		if overload {
			return "pending"
		}
	}
	return state
}

func (s *OverloadProbeService) transition(ctx context.Context, id int64, model string, started time.Time, overload bool) error {
	if !overload {
		// The scheduler snapshot can lag behind a concurrent request. Clear a
		// confirmed pending mark directly in the database, without serializing
		// successful requests for unrelated accounts on the settings row.
		_, err := s.db.ExecContext(ctx, `WITH cleared AS (
            UPDATE accounts SET overload_probe_state='',overload_probe_model=NULL,overload_recheck_at=NULL,overload_probe_since=clock_timestamp(),updated_at=now()
            WHERE id=$1 AND overload_probe_state IN ('pending','protected') AND overload_probe_since<=$2
            AND EXISTS(SELECT 1 FROM overload_probe_settings WHERE enabled AND changed_at<=$2)
            RETURNING id)
            INSERT INTO scheduler_outbox(event_type,account_id) SELECT $3,id FROM cleared`, id, started, SchedulerOutboxEventAccountChanged)
		return err
	}
	// Fetch threshold settings before entering the transaction (also works with a
	// single DB connection). All candidate/state reads below share the lock.
	var thresholds map[string]int
	if s.settings != nil && overload {
		thresholds = s.settings.GetAccountSchedulingThresholds(ctx)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var cronExpr string
	if err = tx.QueryRowContext(ctx, `SELECT recovery_cron FROM overload_probe_settings WHERE enabled AND changed_at <= $1 FOR UPDATE`, started).Scan(&cronExpr); err != nil {
		return err
	}
	var state string
	var creds, extra []byte
	err = tx.QueryRowContext(ctx, `SELECT overload_probe_state,credentials,extra FROM accounts WHERE id=$1 AND deleted_at IS NULL
        AND platform='openai' AND type='oauth' AND parent_account_id IS NULL
        AND (overload_probe_since IS NULL OR overload_probe_since <= $2) FOR UPDATE`, id, started).Scan(&state, &creds, &extra)
	if err != nil {
		return err
	}
	hasPeer := false
	if overload && (state == "pending" || state == "protected") {
		source := Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
		if err = json.Unmarshal(creds, &source.Credentials); err != nil {
			return err
		}
		if len(extra) > 0 {
			if err = json.Unmarshal(extra, &source.Extra); err != nil {
				return err
			}
		}
		hasPeer, err = hasOverloadReplacement(ctx, tx, &source, model, thresholds)
		if err != nil {
			return err
		}
	}
	next := nextOverloadState(state, overload, hasPeer)
	if next == state {
		return nil
	}
	var since time.Time
	if err = tx.QueryRowContext(ctx, `UPDATE accounts SET overload_probe_state=$2,overload_probe_since=clock_timestamp(),updated_at=now(),
        overload_probe_model=CASE WHEN $2::varchar='protected' THEN $3::text END,overload_recheck_at=NULL
		WHERE id=$1 RETURNING overload_probe_since`, id, next, model).Scan(&since); err != nil {
		return err
	}
	if next == "paused" {
		if err = scheduleOverloadRecovery(ctx, tx, id, model, cronExpr, since); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO scheduler_outbox(event_type,account_id) VALUES($1,$2)`, SchedulerOutboxEventAccountChanged, id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	slog.Info("account overload probe state changed", "account_id", id, "model", model, "previous", state, "state", next)
	return nil
}

func scheduleOverloadRecovery(ctx context.Context, tx *sql.Tx, id int64, model, defaultCron string, since time.Time) error {
	var expr string
	err := tx.QueryRowContext(ctx, `SELECT cron_expression FROM scheduled_test_plans WHERE overload_managed AND account_id=$1 FOR UPDATE`, id).Scan(&expr)
	if errors.Is(err, sql.ErrNoRows) {
		expr = defaultCron
	} else if err != nil {
		return err
	}
	next, err := computeNextRun(expr, since)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO scheduled_test_plans(account_id,model_id,cron_expression,next_run_at,overload_managed,protection_started_at)
        VALUES($1,$2,$3::text,overload_next_recovery($3,$5,NULL,$5,$4),true,$5) ON CONFLICT(account_id) WHERE overload_managed DO UPDATE SET
            model_id=excluded.model_id,next_run_at=excluded.next_run_at,protection_started_at=excluded.protection_started_at,
            protection_ended_at=NULL,protection_disabled=false,lease_until=NULL,last_run_at=NULL,updated_at=now()`, id, model, expr, next, since)
	return err
}

// Pausing is account-wide. Every group linked to this account must retain a
// schedulable peer for the model. Unassigned accounts are left available.
func hasOverloadReplacement(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, source *Account, model string, thresholds map[string]int) (bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT mine.group_id,g.require_privacy_set,g.model_allowlist,a.id,a.type,a.credentials,a.extra
        FROM account_groups mine JOIN groups g ON g.id=mine.group_id
        LEFT JOIN account_groups peers ON peers.group_id=mine.group_id AND peers.account_id<>mine.account_id
        LEFT JOIN accounts a ON a.id=peers.account_id AND a.platform='openai' AND a.deleted_at IS NULL
          AND a.parent_account_id IS NULL AND a.schedulable AND a.status='active'
          AND a.overload_probe_state <> 'paused' AND (NOT g.require_oauth_only OR a.type='oauth')
          AND (NOT a.auto_pause_on_expired OR a.expires_at IS NULL OR a.expires_at>now())
          AND (a.overload_until IS NULL OR a.overload_until<=now())
          AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until<=now())
          AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at<=now())
        WHERE mine.account_id=$1 AND g.deleted_at IS NULL`, source.ID)
	if err != nil {
		return false, err
	}
	defer func() { _ = rows.Close() }()
	remaining := map[int64]map[string]bool{}
	for rows.Next() {
		var group int64
		var privacy bool
		var peer sql.NullInt64
		var typ sql.NullString
		var allowlist, creds, extra []byte
		if err = rows.Scan(&group, &privacy, &allowlist, &peer, &typ, &creds, &extra); err != nil {
			return false, err
		}
		needed, ok := remaining[group]
		if !ok {
			var g Group
			g.Platform = PlatformOpenAI
			if len(allowlist) > 0 {
				if err = json.Unmarshal(allowlist, &g.ModelAllowlist); err != nil {
					return false, err
				}
			}
			needed = map[string]bool{model: true}
			for _, m := range localCodexFallbackModelIDs(&g, []Account{*source}) {
				if !isOpenAIImageModel(m) && source.IsModelSupported(m) {
					needed[m] = true
				}
			}
			remaining[group] = needed
		}
		if len(needed) == 0 {
			continue
		}
		if !peer.Valid {
			continue
		}
		a := Account{ID: peer.Int64, Platform: PlatformOpenAI, Type: typ.String, Status: StatusActive, Schedulable: true}
		if err = json.Unmarshal(creds, &a.Credentials); err != nil {
			return false, err
		}
		if len(extra) > 0 {
			if err = json.Unmarshal(extra, &a.Extra); err != nil {
				return false, err
			}
		}
		if privacy && !a.IsPrivacySet() {
			continue
		}
		if EvaluateAccountSchedulingThreshold(&a, thresholds, time.Now()).ShouldPause {
			continue
		}
		for m := range needed {
			if isOpenAICompatibleAccountEligibleForRequest(ctx, &a, PlatformOpenAI, m, false, OpenAIEndpointCapabilityResponses) {
				delete(needed, m)
			}
		}
	}
	if err = rows.Err(); err != nil {
		return false, err
	}
	for _, needed := range remaining {
		if len(needed) > 0 {
			return false, nil
		}
	}
	return len(remaining) > 0, nil
}

func (s *OverloadProbeService) canRunScheduled(ctx context.Context, plan *ScheduledTestPlan) (*Account, bool, error) {
	account, err := s.accounts.GetByID(ctx, plan.AccountID)
	if err != nil {
		return nil, false, err
	}
	if !overloadProbeAccount(account) {
		return account, !plan.OverloadManaged, nil
	}
	cfg, err := s.Settings(ctx)
	if err != nil {
		return nil, false, err
	}
	if !cfg.Enabled {
		return nil, !plan.OverloadManaged, nil
	}
	blocked := account.OverloadProbeState == "paused"
	if !plan.OverloadManaged && !blocked {
		return account, true, nil
	}
	if plan.OverloadManaged && !blocked {
		return account, false, nil
	}
	// Ignore only our own suspension for this pinned test.
	probe := *account
	probe.OverloadProbeState = ""
	if !probe.IsSchedulableForModelWithContext(ctx, plan.ModelID) {
		return account, false, nil
	}
	if paused, _ := shouldAutoPauseOpenAIAccountByQuota(ctx, &probe); paused {
		return account, false, nil
	}
	if s.settings != nil && EvaluateAccountSchedulingThreshold(&probe, s.settings.GetAccountSchedulingThresholds(ctx), time.Now()).ShouldPause {
		return account, false, nil
	}
	return account, true, nil
}

// Reserve a different account for simultaneous channel checks in this group.
// The caller still uses the normal scheduler for eligibility and concurrency.
func (s *OverloadProbeService) rotationPreference(ctx context.Context, groupID int64, model string) (int64, []Account, error) {
	cfg, err := s.Settings(ctx)
	if err != nil || !cfg.Enabled {
		return 0, nil, err
	}
	accounts, err := s.accounts.ListSchedulableByGroupIDAndPlatform(ctx, groupID, PlatformOpenAI)
	if err != nil {
		return 0, nil, err
	}
	ids := make([]int64, 0, len(accounts))
	for i := range accounts {
		a := &accounts[i]
		if overloadProbeAccount(a) && a.OverloadProbeState != "protected" && isOpenAICompatibleAccountEligibleForRequestBeforeProfit(ctx, a, PlatformOpenAI, model, false, "") {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	// A separate statement acquires the lock before taking the READ COMMITTED
	// snapshot used to rank the candidates.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('overload_probe_rotation', $1))`, groupID); err != nil {
		return 0, nil, err
	}
	var chosen int64
	err = tx.QueryRowContext(ctx, `INSERT INTO overload_probe_visits(account_id,visited_at)
        SELECT a.id,clock_timestamp() FROM accounts a LEFT JOIN overload_probe_visits v ON a.id=v.account_id
        WHERE a.id=ANY($1) ORDER BY v.visited_at NULLS FIRST,a.id LIMIT 1
        ON CONFLICT(account_id) DO UPDATE SET visited_at=excluded.visited_at RETURNING account_id`, pq.Array(ids)).Scan(&chosen)
	if err != nil {
		return 0, nil, err
	}
	return chosen, accounts, tx.Commit()
}
