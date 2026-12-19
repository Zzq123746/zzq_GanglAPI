package service

import (
	"context"
	"time"
)

type ReferralEntry struct {
	InviteeID  int64      `json:"invitee_id"`
	Email      string     `json:"email"`
	Inviter    string     `json:"inviter,omitempty"`
	BoundAt    time.Time  `json:"bound_at"`
	Status     string     `json:"status"`
	OrderID    *int64     `json:"order_id,omitempty"`
	SourcePlan string     `json:"source_plan,omitempty"`
	Currency   string     `json:"currency,omitempty"`
	Paid       *float64   `json:"paid,omitempty"`
	DueAt      *time.Time `json:"due_at,omitempty"`
	FirstUseAt *time.Time `json:"first_use_at,omitempty"`
	EarnedAt   *time.Time `json:"earned_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	ClaimedAt  *time.Time `json:"claimed_at,omitempty"`
	Target     *int64     `json:"target,omitempty"`
	Plan       string     `json:"plan,omitempty"`
	Flagged    bool       `json:"flagged,omitempty"`
}

type ReferralDashboard struct {
	Code      string          `json:"code,omitempty"`
	Enabled   bool            `json:"enabled"`
	CanInvite bool            `json:"can_invite"`
	CanBind   bool            `json:"can_bind"`
	Total     int             `json:"total"`
	Paid      int             `json:"paid"`
	Success   int             `json:"success"`
	Pending   float64         `json:"pending"`
	Ready     float64         `json:"ready"`
	Claimed   float64         `json:"claimed"`
	Packs     []ReferralPack  `json:"packs"`
	Items     []ReferralEntry `json:"items"`
}

// Select the winning order, otherwise the earliest eligible one. Each person
// counts once in the totals irrespective of renewals and canceled purchases.
const referralViewCTE = `
 WITH records AS (
 SELECT m.user_id,m.created_at,i.email inviter,u.email,
 o.order_id,o.pay_amount,o.first_use_at,o.due_at,
 r.earned_at,r.expires_at,r.claimed_at,r.pack_order_id,r.amount_usd,
 coalesce(plan.name,'') plan,coalesce(o.source_plan,'') source_plan,coalesce(o.currency,'') currency,
 CASE WHEN r.claimed_at IS NOT NULL THEN 'claimed'
      WHEN r.expires_at<=now() THEN 'expired'
      WHEN r.earned_at IS NOT NULL THEN 'ready'
      WHEN o.status='COMPLETED' THEN 'pending'
      WHEN o.status IN ('REFUNDED','PARTIALLY_REFUNDED') THEN 'refunded'
      WHEN o.status LIKE 'REFUND%' THEN 'frozen'
      WHEN o.order_id IS NOT NULL THEN 'opening'
      ELSE 'registered' END state,
 ($1::bigint=0 AND (SELECT count(*) FROM gangl_referral_members peers
 WHERE peers.inviter_id=m.inviter_id AND peers.created_at>=now()-interval '24 hours')>=20) flagged
 FROM gangl_referral_members m
 JOIN users u ON u.id=m.user_id JOIN users i ON i.id=m.inviter_id
 LEFT JOIN gangl_referral_rewards r ON r.invitee_id=m.user_id
 LEFT JOIN LATERAL (
 SELECT ro.order_id,po.pay_amount,po.status,ro.first_use_at,ro.due_at,src.name source_plan,
 coalesce(nullif(po.provider_snapshot->>'currency',''),'CNY') currency
 FROM gangl_referral_orders ro JOIN payment_orders po ON po.id=ro.order_id
 LEFT JOIN subscription_plans src ON src.id=po.plan_id
 WHERE ro.invitee_id=m.user_id AND (r.order_id IS NULL OR ro.order_id=r.order_id)
 ORDER BY (po.status='COMPLETED') DESC,(po.status IN ('REFUNDED','PARTIALLY_REFUNDED')),ro.due_at LIMIT 1
 ) o ON true
 LEFT JOIN payment_orders target ON target.id=r.pack_order_id
 LEFT JOIN subscription_plans plan ON plan.id=target.plan_id
 WHERE ($1::bigint=0 OR m.inviter_id=$1) AND ($2='' OR i.email ILIKE '%'||$2||'%' OR u.email ILIKE '%'||$2||'%')
 )`

func (a *AffiliateService) ReferralDashboard(ctx context.Context, uid int64, search string, page, size int) (*ReferralDashboard, error) {
	s := a.Referrals
	d := &ReferralDashboard{Enabled: s.Enabled(ctx), Items: []ReferralEntry{}, Packs: []ReferralPack{}}
	if uid > 0 {
		profile, err := a.EnsureUserAffiliate(ctx, uid)
		if err != nil {
			return nil, err
		}
		if d.Enabled {
			if err = s.db.QueryRowContext(ctx, "SELECT gangl_can_invite($1), "+referralCanBindSQL, uid).Scan(&d.CanInvite, &d.CanBind); err != nil {
				return nil, err
			}
			d.CanBind = d.CanBind && profile.InviterID == nil
			if d.CanInvite {
				d.Code = profile.AffCode
			}
		}
		d.Packs, err = referralPacks(ctx, s.db, uid, false)
		if err != nil {
			return nil, err
		}
	}
	err := s.db.QueryRowContext(ctx, referralViewCTE+`
 SELECT count(*),count(order_id),count(earned_at),10*count(*) FILTER(WHERE state='pending'),
 coalesce(sum(amount_usd) FILTER(WHERE state='ready'),0),
 coalesce(sum(amount_usd) FILTER(WHERE state='claimed'),0)
 FROM records`, uid, search).Scan(&d.Total, &d.Paid, &d.Success, &d.Pending, &d.Ready, &d.Claimed)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, referralViewCTE+`
 SELECT user_id,email,inviter,created_at,state,order_id,pay_amount,first_use_at,due_at,earned_at,expires_at,
 claimed_at,pack_order_id,plan,flagged,source_plan,currency FROM records
 ORDER BY (state='ready') DESC,created_at DESC,user_id DESC LIMIT $3 OFFSET $4`, uid, search, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v ReferralEntry
		if err = rows.Scan(&v.InviteeID, &v.Email, &v.Inviter, &v.BoundAt, &v.Status, &v.OrderID, &v.Paid, &v.FirstUseAt, &v.DueAt, &v.EarnedAt, &v.ExpiresAt, &v.ClaimedAt, &v.Target, &v.Plan, &v.Flagged, &v.SourcePlan, &v.Currency); err != nil {
			return nil, err
		}
		if uid > 0 {
			v.Email = maskEmail(v.Email)
			v.Inviter = ""
			v.OrderID = nil
			v.Paid = nil
			v.Currency, v.SourcePlan = "", ""
			v.FirstUseAt = nil
		}
		d.Items = append(d.Items, v)
	}
	return d, rows.Err()
}
