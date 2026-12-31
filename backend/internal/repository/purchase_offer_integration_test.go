//go:build integration

package repository

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestPurchaseOfferSettlement(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	repo := NewUsageBillingRepository(client, integrationDB)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.test", PasswordHash: "test"})
	g := mustCreateGroup(t, client, &service.Group{Name: uuid.NewString(), Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription, RateMultiplier: 1})
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, GroupID: &g.ID, Key: "sk-" + uuid.NewString(), Name: "offer", Quota: 100})
	sub := mustCreateSubscription(t, client, &service.UserSubscription{UserID: user.ID, GroupID: g.ID})
	t.Cleanup(func() {
		for _, row := range []struct {
			query string
			id    int64
		}{
			{`DELETE FROM user_subscriptions WHERE id=$1`, sub.ID},
			{`DELETE FROM api_keys WHERE id=$1`, key.ID},
			{`DELETE FROM groups WHERE id=$1`, g.ID},
			{`DELETE FROM users WHERE id=$1`, user.ID},
		} {
			_, err := integrationDB.ExecContext(ctx, row.query, row.id)
			require.NoError(t, err)
		}
	})
	now := time.Now().UTC()
	setPacks := func() {
		err := client.UserSubscription.UpdateOneID(sub.ID).SetQuotaPacks([]service.SubscriptionQuotaPack{
			{OrderID: 1, AmountUSD: 10, StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(time.Hour)},
			{OrderID: 2, AmountUSD: 10, UsedUSD: 6, LockedRate: .8, StartsAt: now.Add(-time.Hour), ExpiresAt: now.Add(2 * time.Hour)},
		}).Exec(ctx)
		require.NoError(t, err)
	}
	cmd := func(amount float64) *service.UsageBillingCommand {
		return &service.UsageBillingCommand{RequestID: uuid.NewString(), APIKeyID: key.ID, UserID: user.ID, SubscriptionID: &sub.ID,
			SubscriptionCost: amount, APIKeyQuotaCost: amount, SubscriptionPricing: &service.SubscriptionPricing{Normal: amount, Base: amount, KeyQuota: true}}
	}
	setPacks()
	a, b := cmd(2), cmd(8)
	res, err := repo.ApplyBatch(ctx, []*service.UsageBillingCommand{a, b})
	require.NoError(t, err)
	require.Equal(t, 1.6, res[0].Result.SubscriptionCharged)
	require.Equal(t, 7.4, res[1].Result.SubscriptionCharged)
	require.Len(t, res[1].Result.RateCharges, 2)
	require.Equal(t, 8., b.SubscriptionCost)
	replay, err := repo.Apply(ctx, b)
	require.NoError(t, err)
	require.False(t, replay.Applied)
	check := func(expected float64) {
		row, err := client.UserSubscription.Get(ctx, sub.ID)
		require.NoError(t, err)
		require.Equal(t, 5., row.QuotaPacks[0].UsedUSD)
		require.Equal(t, 10., row.QuotaPacks[1].UsedUSD)
		require.Equal(t, .8, row.QuotaPacks[1].LockedRate)
		require.Equal(t, expected, row.DailyUsageUsd)
		require.Equal(t, expected, row.WeeklyUsageUsd)
		apiKey, err := client.APIKey.Get(ctx, key.ID)
		require.NoError(t, err)
		require.Equal(t, expected, apiKey.QuotaUsed)
	}
	check(9)
	setPacks()
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Go(func() { _, errs[i] = repo.Apply(ctx, cmd(1)) })
	}
	wg.Wait()
	for _, e := range errs {
		require.NoError(t, e)
	}
	check(18)
}

func TestPurchaseOfferStorageAndReview(t *testing.T) {
	ctx := context.Background()
	client := testEntClient(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	var userID, orderID, keyID, accountID, usageLogID int64
	offer := service.PurchaseOffer{Enabled: true, Rate: .8, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}
	group := mustCreateGroup(t, client, &service.Group{Name: uuid.NewString(), Platform: service.PlatformOpenAI, SubscriptionType: service.SubscriptionTypeSubscription, RateMultiplier: 1})
	t.Cleanup(func() {
		for _, row := range []struct {
			query string
			id    int64
		}{
			{`DELETE FROM usage_logs WHERE id=$1`, usageLogID},
			{`DELETE FROM payment_audit_logs WHERE order_id=$1::text`, orderID},
			{`DELETE FROM payment_orders WHERE id=$1`, orderID},
			{`DELETE FROM api_keys WHERE id=$1`, keyID},
			{`DELETE FROM accounts WHERE id=$1`, accountID},
			{`DELETE FROM groups WHERE id=$1`, group.ID},
			{`DELETE FROM users WHERE id=$1`, userID},
		} {
			_, err := integrationDB.ExecContext(ctx, row.query, row.id)
			require.NoError(t, err)
		}
	})
	groups := NewGroupRepository(client, integrationDB)
	stored, err := groups.GetByID(ctx, group.ID)
	require.NoError(t, err)
	stored.PurchaseOffer = &offer
	require.NoError(t, groups.Update(ctx, stored))
	stored, err = groups.GetByID(ctx, group.ID)
	require.NoError(t, err)
	require.Equal(t, &offer, stored.PurchaseOffer)
	user := mustCreateUser(t, client, &service.User{Email: uuid.NewString() + "@example.test", PasswordHash: "test"})
	userID = user.ID
	o, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserEmail(user.Email).SetUserName("test").
		SetPaymentType("alipay").SetPaymentTradeNo(uuid.NewString()).SetOutTradeNo(uuid.NewString()).SetRechargeCode(uuid.NewString()).
		SetAmount(50).SetPayAmount(50).SetPaidAt(now).SetExpiresAt(now.Add(-time.Minute)).SetStatus(service.OrderStatusFailed).
		SetOrderType("subscription").SetSubscriptionDays(30).SetSubscriptionGroupID(group.ID).SetClientIP("127.0.0.1").SetSrcHost("example.test").
		SetOrderOffer(&service.OrderOffer{PurchaseOffer: offer, StandardRate: 1}).Save(ctx)
	require.NoError(t, err)
	orderID = o.ID
	require.True(t, service.NeedsOfferReview(o))
	svc := service.NewPaymentService(client, nil, nil, nil, nil, nil, nil, groups, nil)
	require.NoError(t, svc.ReviewOrderOffer(ctx, o.ID, true, "admin"))
	require.Error(t, svc.ReviewOrderOffer(ctx, o.ID, false, "admin"))
	reviewed, err := client.PaymentOrder.Get(ctx, o.ID)
	require.NoError(t, err)
	require.False(t, service.NeedsOfferReview(reviewed))
	require.True(t, *reviewed.OrderOffer.Verified)
	logs := newUsageLogRepositoryWithSQL(client, integrationDB)
	key := mustCreateApiKey(t, client, &service.APIKey{UserID: user.ID, GroupID: &group.ID, Key: "sk-" + uuid.NewString(), Name: "offer"})
	keyID = key.ID
	acct := mustCreateAccount(t, client, &service.Account{Name: uuid.NewString()})
	accountID = acct.ID
	log := &service.UsageLog{UserID: user.ID, APIKeyID: key.ID, AccountID: acct.ID, Model: "test", RequestID: uuid.NewString(), TotalCost: 10, ActualCost: 9, CreatedAt: now, RateMultiplier: .9,
		RateCharges: []service.RateCharge{{OrderID: o.ID, Rate: .8, BaseUSD: 5, ChargedUSD: 4}, {Rate: 1, BaseUSD: 5, ChargedUSD: 5}}}
	_, err = logs.Create(ctx, log)
	require.NoError(t, err)
	usageLogID = log.ID
	saved, err := logs.GetByID(ctx, log.ID)
	require.NoError(t, err)
	require.Equal(t, log.RateCharges, saved.RateCharges)
}
