package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const referralsEnabledKey = "subscription_referrals_enabled"

type ReferralService struct {
	db            *sql.DB
	subscriptions *SubscriptionService
	settings      *SettingService
}

func ProvideAffiliateService(repo AffiliateRepository, settings *SettingService, cache APIKeyAuthCacheInvalidator, billing *BillingCacheService, db *sql.DB, subscriptions *SubscriptionService) *AffiliateService {
	a := NewAffiliateService(repo, settings, cache, billing)
	a.Referrals = &ReferralService{db: db, subscriptions: subscriptions, settings: settings}
	return a
}

func (s *ReferralService) Enabled(ctx context.Context) bool {
	v, err := s.settings.settingRepo.GetValue(ctx, referralsEnabledKey)
	return err == nil && v == "true"
}

func (s *ReferralService) SetEnabled(ctx context.Context, enabled bool) error {
	if err := s.settings.settingRepo.Set(ctx, referralsEnabledKey, strconv.FormatBool(enabled)); err != nil {
		return err
	}
	if s.settings.onUpdate != nil {
		s.settings.onUpdate()
	}
	return nil
}

var errReferralClosed = infraerrors.Conflict("REFERRAL_CLOSED", "已绑定推荐人或已有付款、消费记录，无法绑定")
var errRewardUnavailable = infraerrors.Conflict("REWARD_UNAVAILABLE", "奖励已领取、过期或所选套餐不可用，请刷新")

// The dashboard and the insert use the same history checks. The unique
// membership row also guards against a simultaneous payment or first debit.
const referralCanBindSQL = `
 NOT EXISTS(SELECT FROM gangl_referral_members WHERE user_id=$1)
 AND NOT EXISTS(SELECT FROM payment_orders WHERE user_id=$1 AND paid_at IS NOT NULL)
 AND NOT EXISTS(SELECT FROM user_subscriptions WHERE user_id=$1 AND (status='expired' OR expires_at<=now() OR monthly_usage_usd>0))
 AND NOT EXISTS(SELECT FROM usage_logs WHERE user_id=$1 AND actual_cost>0)`

func (a *AffiliateService) BindSubscriptionInviter(ctx context.Context, uid int64, raw string) error {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if uid < 1 || !isValidAffiliateCodeFormat(code) || !a.Referrals.Enabled(ctx) {
		return ErrAffiliateCodeInvalid
	}
	if _, err := a.EnsureUserAffiliate(ctx, uid); err != nil {
		return err
	}
	tx, err := a.Referrals.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize the infrequent graph edits, including a concurrent A→B and B→A.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(266,1)"); err != nil {
		return err
	}
	var inviter int64
	err = tx.QueryRowContext(ctx, `
 WITH RECURSIVE chain AS (
 SELECT a.user_id,a.inviter_id FROM user_affiliates a JOIN users u ON u.id=a.user_id
 WHERE a.aff_code=$1 AND u.deleted_at IS NULL AND u.status='active' AND gangl_can_invite(a.user_id)
 UNION
 SELECT a.user_id,a.inviter_id FROM user_affiliates a JOIN chain c ON a.user_id=c.inviter_id
 )
 SELECT user_id FROM user_affiliates WHERE aff_code=$1 AND EXISTS(SELECT FROM chain)
 AND NOT EXISTS(SELECT FROM chain WHERE user_id=$2)`, code, uid).Scan(&inviter)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrAffiliateCodeInvalid
	}
	if err != nil {
		return err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `
 INSERT INTO gangl_referral_members(user_id,inviter_id)
 SELECT $1::bigint,$2::bigint WHERE `+referralCanBindSQL+`
 ON CONFLICT DO NOTHING RETURNING user_id`, uid, inviter).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errReferralClosed
	}
	if err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `UPDATE user_affiliates SET inviter_id=$2,updated_at=now()
 WHERE user_id=$1 AND inviter_id IS NULL RETURNING user_id`, uid, inviter).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errReferralClosed
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE user_affiliates SET aff_count=aff_count+1,updated_at=now() WHERE user_id=$1", inviter); err != nil {
		return err
	}
	return tx.Commit()
}

// Commit eligibility separately from delivery. The primary key is the invited
// user, including when the earned credit expires without ever being claimed.
// The order lock serializes the decision with refund requests and callbacks.
const earnReferralSQL = `
WITH due AS MATERIALIZED (
 SELECT ro.order_id,ro.invitee_id,ro.inviter_id,greatest(ro.due_at,o.completed_at) earned
 FROM gangl_referral_orders ro JOIN payment_orders o ON o.id=ro.order_id
 WHERE NOT ro.finished AND ro.due_at<=now() AND o.status='COMPLETED'
 AND o.refund_at IS NULL AND o.refund_amount=0 AND o.completed_at IS NOT NULL
 AND o.user_id=ro.invitee_id AND o.pay_amount>0 AND o.paid_at IS NOT NULL
 ORDER BY ro.due_at,ro.order_id LIMIT 100 FOR UPDATE OF o,ro SKIP LOCKED
), issued AS (
 INSERT INTO gangl_referral_rewards(invitee_id,inviter_id,order_id,earned_at,expires_at,next_attempt)
 SELECT DISTINCT ON(invitee_id) invitee_id,inviter_id,order_id,earned,earned+interval '720 hours',now()
 FROM due ORDER BY invitee_id,earned,order_id ON CONFLICT DO NOTHING
)
UPDATE gangl_referral_orders SET finished=true WHERE order_id IN (SELECT order_id FROM due)`

func (s *ReferralService) run(stop <-chan struct{}) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := s.Settle(ctx)
		cancel()
		if err != nil {
			slog.Warn("settle subscription referrals", "error", err)
		}
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

func (s *ReferralService) Settle(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, earnReferralSQL); err != nil {
		return err
	}
	// A short durable lease keeps separate servers from retrying the same batch.
	rows, err := s.db.QueryContext(ctx, `
 UPDATE gangl_referral_rewards SET next_attempt=now()+interval '5 minutes'
 WHERE invitee_id IN (SELECT invitee_id FROM gangl_referral_rewards
 WHERE claimed_at IS NULL AND next_attempt<=now() AND expires_at>now()
 ORDER BY next_attempt LIMIT 100 FOR UPDATE SKIP LOCKED)
 RETURNING inviter_id,invitee_id`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var jobs [][2]int64
	for rows.Next() {
		var j [2]int64
		if err = rows.Scan(&j[0], &j[1]); err != nil {
			return err
		}
		jobs = append(jobs, j)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, j := range jobs {
		if err = s.claim(ctx, j[0], j[1], 0); err != nil && !errors.Is(err, errRewardUnavailable) {
			slog.Warn("automatic referral delivery", "invitee", j[1], "error", err)
		}
	}
	return nil
}

type ReferralPack struct {
	OrderID        int64     `json:"order_id"`
	SubscriptionID int64     `json:"subscription_id"`
	GroupID        int64     `json:"-"`
	Name           string    `json:"name"`
	ExpiresAt      time.Time `json:"expires_at"`
	Amount         float64   `json:"amount"`
	Remaining      float64   `json:"remaining"`
	Index          int       `json:"-"`
}

type referralQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// A selectable unit is a paid pack, not a group. Several active purchases
// can share a single subscription row. Include fully consumed live packs.
func referralPacks(ctx context.Context, q referralQuerier, uid int64, lock bool) ([]ReferralPack, error) {
	query := `
 SELECT o.id,s.id,s.group_id,coalesce(nullif(sp.name,''),g.name),
 least(s.expires_at,(p->>'expires_at')::timestamptz),
 (p->>'amount_usd')::numeric,greatest(0,(p->>'amount_usd')::numeric-(p->>'used_usd')::numeric),n-1
 FROM user_subscriptions s JOIN groups g ON g.id=s.group_id
 CROSS JOIN LATERAL jsonb_array_elements(s.quota_packs) WITH ORDINALITY AS pack(p,n)
 JOIN payment_orders o ON o.id=(p->>'order_id')::bigint AND o.user_id=s.user_id AND o.subscription_group_id=s.group_id
 LEFT JOIN subscription_plans sp ON sp.id=o.plan_id
 WHERE s.user_id=$1 AND s.deleted_at IS NULL AND s.status='active' AND s.expires_at>now()
 AND g.deleted_at IS NULL AND g.status='active' AND o.status='COMPLETED' AND o.order_type='subscription'
 AND o.paid_at IS NOT NULL AND o.pay_amount>0 AND o.refund_at IS NULL AND o.refund_amount=0
 AND (p->>'starts_at')::timestamptz<=now() AND (p->>'expires_at')::timestamptz>now()
 AND NOT coalesce((p->>'refunded')::boolean,false) AND NOT (p ? 'renew_until')
 ORDER BY s.id,n`
	if lock {
		query += " FOR UPDATE OF s"
	}
	rows, err := q.QueryContext(ctx, query, uid)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	packs := []ReferralPack{}
	for rows.Next() {
		var p ReferralPack
		if err = rows.Scan(&p.OrderID, &p.SubscriptionID, &p.GroupID, &p.Name, &p.ExpiresAt, &p.Amount, &p.Remaining, &p.Index); err != nil {
			return nil, err
		}
		packs = append(packs, p)
	}
	return packs, rows.Err()
}

func (s *ReferralService) Claim(ctx context.Context, uid, invitee, order int64) error {
	if uid <= 0 || invitee <= 0 || order <= 0 {
		return errRewardUnavailable
	}
	return s.claim(ctx, uid, invitee, order)
}

func (s *ReferralService) claim(ctx context.Context, uid, invitee, order int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var amount float64
	err = tx.QueryRowContext(ctx, `SELECT amount_usd FROM gangl_referral_rewards
 WHERE inviter_id=$1 AND invitee_id=$2 AND claimed_at IS NULL AND expires_at>clock_timestamp()
 AND EXISTS(SELECT FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL)
 FOR UPDATE`, uid, invitee).Scan(&amount)
	if errors.Is(err, sql.ErrNoRows) {
		return errRewardUnavailable
	}
	if err != nil {
		return err
	}
	packs, err := referralPacks(ctx, tx, uid, true)
	if err != nil {
		return err
	}
	if order == 0 {
		if len(packs) != 1 {
			return nil
		}
		order = packs[0].OrderID
	}
	for _, p := range packs {
		if p.OrderID != order {
			continue
		}
		// Only amount_usd changes. Preserve the charged value, sort order, order
		// identity and both deadlines, even when metering updates race a claim.
		res, e := tx.ExecContext(ctx, `UPDATE user_subscriptions SET quota_packs=jsonb_set(quota_packs,
   ARRAY[$2::text,'amount_usd'],to_jsonb((quota_packs->($2::int)->>'amount_usd')::numeric+$3::numeric)),
   updated_at=now() WHERE id=$1 AND user_id=$4 AND (quota_packs->($2::int)->>'order_id')::bigint=$5
   AND expires_at>clock_timestamp() AND (quota_packs->($2::int)->>'expires_at')::timestamptz>clock_timestamp()
   AND NOT coalesce((quota_packs->($2::int)->>'refunded')::boolean,false)`, p.SubscriptionID, strconv.Itoa(p.Index), amount, uid, order)
		if e != nil {
			return e
		}
		if count, e := res.RowsAffected(); e != nil || count != 1 {
			return errRewardUnavailable
		}
		res, e = tx.ExecContext(ctx, `UPDATE gangl_referral_rewards SET claimed_at=clock_timestamp(),
  subscription_id=$2,pack_order_id=$3,pack_expires_at=$4,next_attempt=NULL
  WHERE invitee_id=$1 AND expires_at>clock_timestamp() AND claimed_at IS NULL`, invitee, p.SubscriptionID, order, p.ExpiresAt)
		if e != nil {
			return e
		}
		if n, e := res.RowsAffected(); e != nil || n != 1 {
			return errRewardUnavailable
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return s.subscriptions.invalidateSubscriptionCaches(uid, p.GroupID)
	}
	return errRewardUnavailable
}
