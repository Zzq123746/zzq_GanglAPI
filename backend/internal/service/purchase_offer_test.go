//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestPurchaseOfferWindowAndSnapshot(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	now := time.Now().UTC()
	offer := &PurchaseOffer{Enabled: true, Rate: .8, StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Minute)}
	require.True(t, offer.Active(offer.StartsAt))
	require.True(t, offer.Active(offer.EndsAt.Add(-time.Nanosecond)))
	require.False(t, offer.Active(offer.EndsAt))
	require.False(t, offer.Active(offer.StartsAt.Add(-time.Second)))
	g := &Group{ID: 7, RateMultiplier: 1, SubscriptionType: SubscriptionTypeSubscription}
	require.NoError(t, g.configurePurchaseOffer(offer))
	p := &PaymentService{entClient: client}
	user, err := client.User.Create().SetEmail("offer@example.test").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	plan := &dbent.SubscriptionPlan{ID: 2, GroupID: 7, Price: 50, ValidityDays: 30, ValidityUnit: "day"}
	cfg := &PaymentConfig{Enabled: true, OrderTimeoutMin: 30, MaxPendingOrders: 10}
	create := func() *dbent.PaymentOrder {
		order, err := p.createOrderInTx(ctx, CreateOrderRequest{UserID: user.ID, OrderType: payment.OrderTypeSubscription, PaymentType: payment.TypeAlipay}, &User{ID: user.ID, Email: user.Email}, &validatedSubscriptionPlan{group: g, plan: plan}, cfg, 50, 50, 0, 50, 0, nil)
		require.NoError(t, err)
		return order
	}
	o := create()
	require.NotNil(t, o.OrderOffer)
	require.Equal(t, .8, create().OrderOffer.Rate)
	offer.EndsAt = now.Add(-time.Second)
	require.Nil(t, create().OrderOffer)
	require.Equal(t, .8, orderLockedRate(o))
	require.Equal(t, 50., o.PayAmount)
	late := o.ExpiresAt.Add(time.Second)
	o.PaidAt = &late
	require.True(t, NeedsOfferReview(o))
	require.Zero(t, orderLockedRate(o))
	for _, onTime := range []bool{true, false} {
		o.OrderOffer.Verified = &onTime
		require.False(t, NeedsOfferReview(o))
		if onTime {
			require.Equal(t, .8, orderLockedRate(o))
		} else {
			require.Zero(t, orderLockedRate(o))
		}
	}
	offer.Rate = 1
	require.Error(t, g.configurePurchaseOffer(offer))
	offer.Rate = 0
	require.Error(t, g.configurePurchaseOffer(offer))
	require.NoError(t, g.configurePurchaseOffer(&PurchaseOffer{}))
	require.Nil(t, g.PurchaseOffer)
}

func TestPurchaseOfferFulfillmentKeepsRateAndExpiry(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	now := time.Now().UTC()
	o := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPaid, now)
	o, err := client.PaymentOrder.UpdateOneID(o.ID).SetSubscriptionQuotaUsd(100).SetOrderOffer(&OrderOffer{PurchaseOffer: PurchaseOffer{Enabled: true, Rate: .8, EndsAt: now.Add(-time.Minute)}}).Save(ctx)
	require.NoError(t, err)
	subRepo := newSubscriptionUserSubRepoStub()
	groupRepo := &subscriptionGroupRepoStub{group: &Group{ID: 7, RateMultiplier: 1, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}}
	p := &PaymentService{entClient: client, groupRepo: groupRepo, subscriptionSvc: NewSubscriptionService(groupRepo, subRepo, nil, nil, nil)}
	for range 2 {
		require.NoError(t, p.ExecuteSubscriptionFulfillment(ctx, o.ID))
	}
	sub, err := subRepo.GetByUserIDAndGroupID(ctx, o.UserID, 7)
	require.NoError(t, err)
	require.Len(t, sub.QuotaPacks, 1)
	require.Equal(t, .8, sub.CurrentLockedRate(now))
	require.True(t, sub.QuotaPacks[0].ExpiresAt.Equal(o.PaidAt.Add(720*time.Hour)))
}

func TestPurchaseOfferMeter(t *testing.T) {
	now := time.Now()
	sub := UserSubscription{Status: SubscriptionStatusActive, ExpiresAt: now.Add(time.Hour), QuotaPacks: []SubscriptionQuotaPack{
		{OrderID: 1, AmountUSD: 500, ExpiresAt: now.Add(time.Minute)},
		{OrderID: 2, LockedRate: .8, AmountUSD: 5, UsedUSD: 1, ExpiresAt: now.Add(time.Hour)},
		{OrderID: 3, LockedRate: .2, AmountUSD: 100, UsedUSD: 1, ExpiresAt: now.Add(time.Minute), Refunded: true},
		{OrderID: 4, LockedRate: .2, AmountUSD: 100, UsedUSD: 1, ExpiresAt: now},
	}}
	require.Equal(t, .8, sub.CurrentLockedRate(now))
	charged, parts := sub.NewMeter(now).Charge(10, 10)
	require.Equal(t, 9., charged)
	require.Equal(t, []RateCharge{{OrderID: 2, Rate: .8, BaseUSD: 5, ChargedUSD: 4}, {OrderID: 1, Rate: 1, BaseUSD: 5, ChargedUSD: 5}}, parts)
	m := sub.NewMeter(now)
	charged, _ = m.Charge(5, 20)
	require.Equal(t, 4., charged)
	charged, parts = m.Charge(1, 2)
	require.Equal(t, 2., charged)
	require.Empty(t, parts)
	sub.QuotaPacks[0].UsedUSD = 498
	charged, parts = sub.NewMeter(now).Charge(5, 5)
	require.Equal(t, 4.4, charged)
	require.Len(t, parts, 2)
	sub.QuotaPacks = nil
	sub.addRateTerm(2, .6, now, now.Add(time.Hour))
	m = sub.NewMeter(now)
	for range 2 {
		charged, _ = m.Charge(2, 3)
		require.Equal(t, 1.2, charged)
	}
	require.Zero(t, sub.CurrentLockedRate(now.Add(time.Hour)))
}
