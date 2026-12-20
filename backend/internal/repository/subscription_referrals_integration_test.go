//go:build integration

package repository

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/service"
	dbmigrations "github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestSubscriptionReferralEligibilityMigration(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	_, err := tx.ExecContext(ctx, `
 CREATE TEMP TABLE gangl_referral_members(user_id bigint PRIMARY KEY, inviter_id bigint);
 CREATE TEMP TABLE user_subscriptions(user_id bigint, monthly_usage_usd numeric, weekly_usage_usd numeric, daily_usage_usd numeric, quota_packs jsonb);
 CREATE TEMP TABLE usage_logs(user_id bigint, billing_type int, actual_cost numeric);
 CREATE TEMP TABLE gangl_referral_orders(invitee_id bigint, first_use_at timestamptz);
	CREATE TEMP TABLE payment_orders(user_id bigint, order_type text, plan_id bigint, subscription_days int, subscription_quota_usd numeric, pay_amount numeric, amount numeric, status text, paid_at timestamptz, completed_at timestamptz, refund_at timestamptz, refund_amount numeric);
 INSERT INTO gangl_referral_members VALUES (1, 9), (2, NULL), (3, NULL), (4, NULL);
 INSERT INTO user_subscriptions VALUES (1,0,0,0,'[{"used_usd":0.01}]'), (2,0,0,0,'[{"used_usd":0}]'), (5,0,0,1,NULL);
 INSERT INTO usage_logs VALUES (2,1,0), (2,0,10), (3,1,0.01);
 INSERT INTO gangl_referral_orders VALUES (2,NULL), (4,now());`)
	require.NoError(t, err)
	migration, err := dbmigrations.FS.ReadFile("267_gangl_referrer_quota_usage.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = tx.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	migration, err = dbmigrations.FS.ReadFile("268_gangl_referrer_paid_eligibility.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = tx.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	var used string
	var inviter int64
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT string_agg(user_id::text, ',' ORDER BY user_id), max(inviter_id)
 FROM gangl_referral_members WHERE has_used_quota`).Scan(&used, &inviter))
	require.Equal(t, "1,3,4,5", used)
	require.Equal(t, int64(9), inviter)
	_, err = tx.ExecContext(ctx, `INSERT INTO payment_orders VALUES (6,'subscription',99,30,50,50,50,'COMPLETED',now(),now(),NULL,0)`)
	require.NoError(t, err)
	var canInvite bool
	require.NoError(t, tx.QueryRowContext(ctx, `SELECT gangl_can_invite(6)`).Scan(&canInvite))
	require.True(t, canInvite)
}

func TestSubscriptionReferralLifecycle(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	db := integrationDB
	repo := NewUserSubscriptionRepository(client)
	subSvc := service.NewSubscriptionService(nil, repo, nil, client, nil)
	settings := service.NewSettingService(NewSettingRepository(client), nil)
	a := service.ProvideAffiliateService(NewAffiliateRepository(client, db), settings, nil, nil, db, subSvc)
	pay := service.NewPaymentService(client, nil, nil, nil, subSvc, nil, nil, nil, a)
	now := time.Now().UTC().Truncate(time.Microsecond)
	group, err := client.Group.Create().SetName(fmt.Sprintf("referral-%d", now.UnixNano())).SetStatus("active").Save(ctx)
	require.NoError(t, err)
	var users []int64
	t.Cleanup(func() {
		for _, id := range users {
			for _, q := range []string{"DELETE FROM gangl_referral_rewards WHERE invitee_id=$1", "DELETE FROM gangl_referral_orders WHERE invitee_id=$1", "DELETE FROM gangl_referral_members WHERE user_id=$1", "DELETE FROM payment_audit_logs WHERE order_id IN (SELECT id::text FROM payment_orders WHERE user_id=$1)", "DELETE FROM payment_orders WHERE user_id=$1", "DELETE FROM user_subscriptions WHERE user_id=$1", "DELETE FROM user_affiliates WHERE user_id=$1", "DELETE FROM users WHERE id=$1"} {
				_, e := db.ExecContext(ctx, q, id)
				require.NoError(t, e)
			}
		}
		_, e := db.ExecContext(ctx, "DELETE FROM groups WHERE id=$1", group.ID)
		require.NoError(t, e)
	})
	user := func() int64 {
		u, e := client.User.Create().SetEmail(fmt.Sprintf("user%d-%d@example.com", len(users), now.UnixNano())).SetPasswordHash("hash").SetStatus("active").Save(ctx)
		require.NoError(t, e)
		users = append(users, u.ID)
		return u.ID
	}
	code := func(id int64) string {
		p, e := a.EnsureUserAffiliate(ctx, id)
		require.NoError(t, e)
		return p.AffCode
	}
	buy := func(uid int64, age time.Duration) (int64, int64) {
		at := now.Add(-age)
		order, e := client.PaymentOrder.Create().SetUserID(uid).SetUserName("ref-user").SetUserEmail("ref@example.com").SetFeeRate(0).SetPaymentTradeNo(fmt.Sprint(time.Now().UnixNano())).SetClientIP("127.0.0.1").SetSrcHost("localhost").SetRechargeCode(fmt.Sprint(time.Now().UnixNano())).SetAmount(50).SetPayAmount(50).SetOrderType("subscription").
			SetSubscriptionGroupID(group.ID).SetSubscriptionQuotaUsd(50).SetSubscriptionDays(30).SetPlanID(9999).
			SetOutTradeNo(fmt.Sprintf("ref_%d_%d", uid, time.Now().UnixNano())).SetProviderKey(payment.TypeManual).SetPaymentType("alipay").
			SetStatus("COMPLETED").SetPaidAt(at).SetCompletedAt(at).SetExpiresAt(now.Add(time.Hour)).Save(ctx)
		require.NoError(t, e)
		p := service.SubscriptionQuotaPack{OrderID: order.ID, StartsAt: at, ExpiresAt: at.Add(720 * time.Hour), AmountUSD: 50}
		sub, e := repo.GetByUserIDAndGroupID(ctx, uid, group.ID)
		if e != nil {
			s, e := client.UserSubscription.Create().SetUserID(uid).SetGroupID(group.ID).SetStartsAt(at).SetExpiresAt(p.ExpiresAt).SetStatus("active").SetQuotaPacks([]service.SubscriptionQuotaPack{p}).Save(ctx)
			require.NoError(t, e)
			return order.ID, s.ID
		}
		sub.QuotaPacks = append(sub.QuotaPacks, p)
		if p.ExpiresAt.After(sub.ExpiresAt) {
			sub.ExpiresAt = p.ExpiresAt
		}
		require.NoError(t, repo.Update(ctx, sub))
		return order.ID, sub.ID
	}
	check := func(uid int64) *service.ReferralDashboard {
		require.NoError(t, a.Referrals.Settle(ctx))
		d, e := a.ReferralDashboard(ctx, uid, "", 1, 20)
		require.NoError(t, e)
		return d
	}
	sponsor, first, second := user(), user(), user()
	require.True(t, check(sponsor).CanBind)
	require.Empty(t, check(sponsor).Code)
	_, sid := buy(sponsor, time.Hour)
	require.False(t, check(sponsor).CanBind)
	require.True(t, check(sponsor).CanInvite)
	require.Equal(t, code(sponsor), check(sponsor).Code)
	require.True(t, check(first).CanBind)
	require.NoError(t, a.BindInviterByCode(ctx, first, code(sponsor)))
	require.False(t, check(first).CanBind)
	require.NoError(t, repo.IncrementUsage(ctx, sid, 3.66))
	require.True(t, check(sponsor).CanInvite)
	require.Error(t, a.BindSubscriptionInviter(ctx, sponsor, code(sponsor)))
	require.Error(t, a.BindSubscriptionInviter(ctx, sponsor, code(first)))
	require.Error(t, a.BindSubscriptionInviter(ctx, first, code(second)))
	firstOrder, fid := buy(first, time.Minute)
	require.Equal(t, 10., check(sponsor).Pending)
	require.NoError(t, repo.IncrementUsage(ctx, fid, 0))
	require.True(t, check(first).CanInvite)
	require.Zero(t, check(sponsor).Success)
	require.NoError(t, repo.IncrementUsage(ctx, fid, .01))
	require.True(t, check(first).CanInvite)
	require.Error(t, pay.RequestRefund(ctx, firstOrder, first, "used"))
	d := check(sponsor)
	require.Equal(t, 10., d.Claimed)
	require.Nil(t, d.Items[0].OrderID)
	require.Empty(t, d.Items[0].Currency)
	admin, err := a.ReferralDashboard(ctx, 0, fmt.Sprint(now.UnixNano()), 1, 20)
	require.NoError(t, err)
	require.Len(t, admin.Items, 1)
	require.Equal(t, "CNY", admin.Items[0].Currency)
	require.Equal(t, firstOrder, *admin.Items[0].OrderID)
	require.Contains(t, d.Items[0].Email, "*")
	sub, e := repo.GetByID(ctx, sid)
	require.NoError(t, e)
	require.Len(t, sub.QuotaPacks, 1)
	require.Equal(t, 60., sub.QuotaPacks[0].AmountUSD)
	require.Equal(t, 3.66, sub.QuotaPacks[0].UsedUSD)
	require.Equal(t, 56.34, sub.PackTotalsAt(now).RemainingUSD)
	buy(first, 169*time.Hour)
	require.Equal(t, 10., check(sponsor).Claimed)
	target, _ := buy(sponsor, time.Minute)
	require.NoError(t, a.BindSubscriptionInviter(ctx, second, code(sponsor)))
	order, _ := buy(second, time.Hour)
	require.True(t, check(second).CanInvite)
	require.NoError(t, pay.RequestRefund(ctx, order, second, "unused"))
	require.Equal(t, "frozen", check(sponsor).Items[0].Status)
	require.NoError(t, pay.CancelPackRefund(ctx, order, second, "test"))
	require.Equal(t, 10., check(sponsor).Pending)
	require.NoError(t, pay.RequestRefund(ctx, order, second, "unused"))
	// The user requested on time. Simulate the seventh day passing during review.
	_, err = db.ExecContext(ctx, "UPDATE payment_orders SET paid_at=paid_at-interval '7 days',refund_requested_at=refund_requested_at-interval '7 days' WHERE id=$1", order)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, "UPDATE gangl_referral_orders SET due_at=now()-interval '1 hour' WHERE order_id=$1", order)
	require.NoError(t, err)
	require.Equal(t, "frozen", check(sponsor).Items[0].Status)
	require.False(t, check(second).CanInvite)
	require.NoError(t, pay.RecordManualPackRefund(ctx, order, "admin", "refund-receipt"))
	require.Equal(t, "refunded", check(sponsor).Items[0].Status)
	require.False(t, check(second).CanInvite)
	require.Error(t, a.BindSubscriptionInviter(ctx, second, code(first)))
	late, _ := buy(second, 168*time.Hour)
	require.True(t, check(second).CanInvite)
	require.Error(t, pay.RequestRefund(ctx, late, second, "late"))
	require.Equal(t, 10., check(sponsor).Ready)
	require.Error(t, a.Referrals.Claim(ctx, first, second, target))
	require.Error(t, a.Referrals.Claim(ctx, sponsor, second, late))
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); _ = a.Referrals.Claim(ctx, sponsor, second, target) }()
	}
	wg.Wait()
	d = check(sponsor)
	require.Equal(t, 20., d.Claimed)
	require.Len(t, d.Packs, 2)
	require.Equal(t, 60., d.Packs[1].Amount)
	require.Equal(t, 60., d.Packs[0].Amount)
	require.Equal(t, 2, d.Success)
	// A used order and an unused renewal are assessed separately for refunds.
	require.NoError(t, pay.RequestRefund(ctx, target, sponsor, "unused renewal"))
	require.NoError(t, pay.RecordManualPackRefund(ctx, target, "admin", "returned-renewal"))
	d = check(sponsor)
	require.True(t, d.CanInvite)
	require.Len(t, d.Packs, 1)
	require.Equal(t, 70., d.Packs[0].Amount)

	// A newly paid user can invite immediately without using quota or waiting.
	// The first payment permanently prevents entering another person's code.
	unlinked, friend := user(), user()
	buy(unlinked, time.Minute)
	require.Error(t, a.BindSubscriptionInviter(ctx, unlinked, code(sponsor)))
	require.False(t, check(unlinked).CanBind)
	require.True(t, check(unlinked).CanInvite)
	require.NoError(t, a.BindSubscriptionInviter(ctx, friend, code(unlinked)))
	require.Zero(t, check(sponsor).Pending)

	// A request made on time holds eligibility until closed without a refund.
	review := user()
	reviewOrder, _ := buy(review, time.Hour)
	require.True(t, check(review).CanInvite)
	require.NoError(t, pay.RequestRefund(ctx, reviewOrder, review, "unused"))
	_, err = db.ExecContext(ctx, "UPDATE payment_orders SET paid_at=paid_at-interval '7 days',refund_requested_at=refund_requested_at-interval '7 days' WHERE id=$1", reviewOrder)
	require.NoError(t, err)
	require.False(t, check(review).CanInvite)
	require.NoError(t, pay.CancelPackRefund(ctx, reviewOrder, review, "withdrawn"))
	require.True(t, check(review).CanInvite)

	// A past successful subscription keeps eligibility. A renewal wakes the 30-day claim.
	dormant, third := user(), user()
	buy(dormant, 721*time.Hour)
	require.NoError(t, a.BindSubscriptionInviter(ctx, third, code(dormant)))
	buy(third, 169*time.Hour)
	require.Equal(t, 10., check(dormant).Ready)
	buy(dormant, time.Minute)
	require.Equal(t, 10., check(dormant).Claimed)

	// Another sponsor misses the window. No replay on renewal or repeat purchase.
	expired, fourth := user(), user()
	buy(expired, 721*time.Hour)
	require.NoError(t, a.BindSubscriptionInviter(ctx, fourth, code(expired)))
	buy(fourth, 169*time.Hour)
	require.Equal(t, 10., check(expired).Ready)
	_, err = db.ExecContext(ctx, "UPDATE gangl_referral_rewards SET earned_at=now()-interval '721 hours',expires_at=now()-interval '1 hour' WHERE invitee_id=$1", fourth)
	require.NoError(t, err)
	newOrder, _ := buy(expired, time.Minute)
	buy(fourth, 169*time.Hour)
	d = check(expired)
	require.Equal(t, "expired", d.Items[0].Status)
	require.Zero(t, d.Claimed)
	require.Zero(t, d.Ready)
	require.Error(t, a.Referrals.Claim(ctx, expired, fourth, newOrder))

	t.Run("refunding the unused middle plan preserves the original claim deadline", func(t *testing.T) {
		parent, middle, child := user(), user(), user()
		buy(parent, time.Hour)
		require.NoError(t, a.BindSubscriptionInviter(ctx, middle, code(parent)))
		unused, _ := buy(middle, time.Minute)
		require.NoError(t, a.BindSubscriptionInviter(ctx, child, code(middle)))
		_, childSub := buy(child, time.Second)
		require.NoError(t, repo.IncrementUsage(ctx, childSub, .01))

		before := check(middle)
		require.Len(t, before.Packs, 1)
		require.Equal(t, 60., before.Packs[0].Remaining)
		require.Equal(t, 10., before.Claimed)
		require.Len(t, before.Items, 1)
		reward := before.Items[0]
		require.NotNil(t, reward.EarnedAt)
		require.NotNil(t, reward.ExpiresAt)
		require.Equal(t, 30*24*time.Hour, reward.ExpiresAt.Sub(*reward.EarnedAt))
		require.Zero(t, check(parent).Success)

		require.NoError(t, pay.RequestRefund(ctx, unused, middle, "unused"))
		require.NoError(t, pay.RecordManualPackRefund(ctx, unused, "admin", "unused-middle-refund"))
		after := check(middle)
		require.False(t, after.CanInvite)
		require.Empty(t, after.Packs)
		require.Zero(t, after.Claimed)
		require.Equal(t, 10., after.Ready)
		require.Len(t, after.Items, 1)
		require.Equal(t, reward.ExpiresAt, after.Items[0].ExpiresAt)
		require.Zero(t, check(parent).Success)

		replacement, _ := buy(middle, time.Second)
		renewed := check(middle)
		require.Len(t, renewed.Packs, 1)
		require.Equal(t, replacement, renewed.Packs[0].OrderID)
		require.Equal(t, 60., renewed.Packs[0].Remaining)
		require.Equal(t, 10., renewed.Claimed)
		require.Zero(t, renewed.Ready)
		require.Error(t, a.Referrals.Claim(ctx, middle, child, replacement))
	})
}
