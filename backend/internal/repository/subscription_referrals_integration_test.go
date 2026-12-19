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
	"github.com/stretchr/testify/require"
)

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
	buy := func(uid int64, age time.Duration, used float64) (int64, int64) {
		at := now.Add(-age)
		order, e := client.PaymentOrder.Create().SetUserID(uid).SetUserName("ref-user").SetUserEmail("ref@example.com").SetFeeRate(0).SetPaymentTradeNo(fmt.Sprint(time.Now().UnixNano())).SetClientIP("127.0.0.1").SetSrcHost("localhost").SetRechargeCode(fmt.Sprint(time.Now().UnixNano())).SetAmount(50).SetPayAmount(50).SetOrderType("subscription").
			SetSubscriptionGroupID(group.ID).SetSubscriptionQuotaUsd(50).SetSubscriptionDays(30).SetPlanID(9999).
			SetOutTradeNo(fmt.Sprintf("ref_%d_%d", uid, time.Now().UnixNano())).SetProviderKey(payment.TypeManual).SetPaymentType("alipay").
			SetStatus("COMPLETED").SetPaidAt(at).SetCompletedAt(at).SetExpiresAt(now.Add(time.Hour)).Save(ctx)
		require.NoError(t, e)
		p := service.SubscriptionQuotaPack{OrderID: order.ID, StartsAt: at, ExpiresAt: at.Add(720 * time.Hour), AmountUSD: 50, UsedUSD: used}
		sub, e := repo.GetByUserIDAndGroupID(ctx, uid, group.ID)
		if e != nil {
			s, e := client.UserSubscription.Create().SetUserID(uid).SetGroupID(group.ID).SetStartsAt(at).SetExpiresAt(p.ExpiresAt).SetStatus("active").SetQuotaPacks([]service.SubscriptionQuotaPack{p}).Save(ctx)
			require.NoError(t, e)
			return order.ID, s.ID
		}
		sub.QuotaPacks = append(sub.QuotaPacks, p)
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
	require.Error(t, a.BindSubscriptionInviter(ctx, sponsor, code(sponsor)))
	require.NoError(t, a.BindSubscriptionInviter(ctx, first, code(sponsor)))
	require.Error(t, a.BindSubscriptionInviter(ctx, sponsor, code(first)))
	require.Error(t, a.BindSubscriptionInviter(ctx, first, code(second)))
	_, sid := buy(sponsor, time.Hour, 3.66)
	require.Error(t, a.BindSubscriptionInviter(ctx, sponsor, code(second)))
	firstOrder, fid := buy(first, time.Minute, 0)
	require.Equal(t, 10., check(sponsor).Pending)
	require.NoError(t, repo.IncrementUsage(ctx, fid, 0))
	require.Zero(t, check(sponsor).Success)
	require.NoError(t, repo.IncrementUsage(ctx, fid, .01))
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
	buy(first, 169*time.Hour, 0)
	require.Equal(t, 10., check(sponsor).Claimed)
	target, _ := buy(sponsor, time.Minute, 0)
	require.NoError(t, a.BindSubscriptionInviter(ctx, second, code(sponsor)))
	order, _ := buy(second, time.Hour, 0)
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
	require.NoError(t, pay.RecordManualPackRefund(ctx, order, "admin", "refund-receipt"))
	require.Equal(t, "refunded", check(sponsor).Items[0].Status)
	require.Error(t, a.BindSubscriptionInviter(ctx, second, code(first)))
	late, _ := buy(second, 169*time.Hour, 0)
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
	// Earn before the sponsor subscribes. A paid renewal wakes the 30-day claim.
	dormant, third := user(), user()
	require.NoError(t, a.BindSubscriptionInviter(ctx, third, code(dormant)))
	buy(third, 169*time.Hour, 0)
	require.Equal(t, 10., check(dormant).Ready)
	buy(dormant, time.Minute, 0)
	require.Equal(t, 10., check(dormant).Claimed)

	// Another sponsor misses the window. No replay on renewal or repeat purchase.
	expired, fourth := user(), user()
	require.NoError(t, a.BindSubscriptionInviter(ctx, fourth, code(expired)))
	buy(fourth, 169*time.Hour, 0)
	require.Equal(t, 10., check(expired).Ready)
	_, err = db.ExecContext(ctx, "UPDATE gangl_referral_rewards SET earned_at=now()-interval '721 hours',expires_at=now()-interval '1 hour' WHERE invitee_id=$1", fourth)
	require.NoError(t, err)
	newOrder, _ := buy(expired, time.Minute, 0)
	buy(fourth, 169*time.Hour, 0)
	d = check(expired)
	require.Equal(t, "expired", d.Items[0].Status)
	require.Zero(t, d.Claimed)
	require.Zero(t, d.Ready)
	require.Error(t, a.Referrals.Claim(ctx, expired, fourth, newOrder))
}
