//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSubscriptionPacksFulfillmentPaidAtAndRetry(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPaid, time.Now())
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetSubscriptionQuotaUsd(110).Save(ctx)
	require.NoError(t, err)
	limit := 150.0
	groups := &subscriptionGroupRepoStub{group: &Group{ID: 7, Status: StatusActive, SubscriptionType: SubscriptionTypeSubscription, MonthlyLimitUSD: &limit}}
	repo := newSubscriptionUserSubRepoStub()
	svc := NewSubscriptionService(groups, repo, nil, nil, nil)
	pay := &PaymentService{entClient: client, subscriptionSvc: svc, groupRepo: groups}
	require.NoError(t, pay.ExecuteSubscriptionFulfillment(ctx, order.ID))
	require.NoError(t, pay.ExecuteSubscriptionFulfillment(ctx, order.ID))
	sub, err := repo.GetByUserIDAndGroupID(ctx, order.UserID, 7)
	require.NoError(t, err)
	require.Len(t, sub.QuotaPacks, 1)
	require.Equal(t, 110.0, sub.QuotaPacks[0].AmountUSD)
	require.True(t, sub.QuotaPacks[0].StartsAt.Equal(*order.PaidAt))
	require.True(t, sub.ExpiresAt.Equal(order.PaidAt.Add(30*24*time.Hour)))
}

func TestSubscriptionPacksRepurchaseKeepsOldUsageAndIndependentExpiry(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 10, 55, 0, 0, time.UTC)
	start := now.Add(-48 * time.Hour)
	end := start.Add(monthlyPackDuration)
	repo := newSubscriptionUserSubRepoStub()
	repo.seed(&UserSubscription{ID: 7, UserID: 1, GroupID: 3, Status: SubscriptionStatusActive, StartsAt: start, ExpiresAt: end, MonthlyWindowStart: &start, MonthlyUsageUSD: 109.7, DailyUsageUSD: 22, WeeklyUsageUSD: 30})
	limit := 110.0
	group := &Group{ID: 3, SubscriptionType: SubscriptionTypeSubscription, MonthlyLimitUSD: &limit}
	svc := NewSubscriptionService(&subscriptionGroupRepoStub{group: group}, repo, nil, nil, nil)
	svc.now = func() time.Time { return now }
	input := &AssignSubscriptionInput{UserID: 1, GroupID: 3, ValidityDays: 30, Notes: paymentSubscriptionOrderNote(100), orderID: 100}
	sub, reused, err := svc.AssignOrExtendSubscription(ctx, input)
	require.NoError(t, err)
	require.True(t, reused)
	require.Len(t, sub.QuotaPacks, 2)
	require.Equal(t, end, sub.QuotaPacks[0].ExpiresAt)
	require.Equal(t, now.Add(monthlyPackDuration), sub.ExpiresAt)
	require.Equal(t, 22.0, sub.DailyUsageUSD)
	require.Equal(t, 30.0, sub.WeeklyUsageUSD)
	require.Equal(t, 110.30, sub.PackTotalsAt(now).RemainingUSD)
	require.True(t, sub.checkMonthlyAt(group, 110.30, now))
	require.False(t, sub.checkMonthlyAt(group, 110.31, now))
	require.Equal(t, 110.0, sub.PackTotalsAt(end).RemainingUSD)
	require.False(t, sub.checkMonthlyAt(group, 0, sub.ExpiresAt))
	sub, _, err = svc.AssignOrExtendSubscription(ctx, input)
	require.NoError(t, err)
	require.Len(t, sub.QuotaPacks, 2)
	require.NoError(t, svc.setPackRefunded(ctx, 7, 100, true))
	sub, err = repo.GetByID(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 0.30, sub.PackTotalsAt(now).RemainingUSD)
	require.NoError(t, svc.setPackRefunded(ctx, 7, 100, false))
	sub, err = repo.GetByID(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, 110.30, sub.PackTotalsAt(now).RemainingUSD)
}

func TestRevokeSubscriptionPackTargetsOneGrantAcrossNewPurchases(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	expiry := now.Add(monthlyPackDuration)
	pack := SubscriptionQuotaPack{OrderID: 11, StartsAt: now, ExpiresAt: expiry, AmountUSD: 50, UsedUSD: 33.81}
	sub := &UserSubscription{ID: 7, UserID: 2, GroupID: 3, Status: SubscriptionStatusActive, ExpiresAt: expiry, QuotaPacks: []SubscriptionQuotaPack{pack}}
	key := SubscriptionPackKey(sub.ID, pack)
	// Another order with the same grant dates and a concurrent debit must
	// neither invalidate the selected grant nor cause a different deletion.
	sub.QuotaPacks[0].UsedUSD++
	pack.OrderID, pack.UsedUSD = 12, 0
	sub.QuotaPacks = append(sub.QuotaPacks, pack)
	repo := newSubscriptionUserSubRepoStub()
	repo.seed(sub)
	svc := NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	require.ErrorIs(t, svc.RevokeSubscriptionPack(ctx, 7, SubscriptionPackKey(8, pack)), ErrSubscriptionPackChanged)
	require.NoError(t, svc.RevokeSubscriptionPack(ctx, 7, key))
	require.ErrorIs(t, svc.RevokeSubscriptionPack(ctx, 7, key), ErrSubscriptionPackChanged)
	got, err := repo.GetByID(ctx, 7)
	require.NoError(t, err)
	require.Equal(t, []SubscriptionQuotaPack{pack}, got.QuotaPacks)
	require.Equal(t, 50.0, got.PackTotalsAt(now).RemainingUSD)
}

func TestRevokeSubscriptionPackPreservesLegacyGrant(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	sub := &UserSubscription{ID: 1, Status: SubscriptionStatusActive, ExpiresAt: MaxExpiresAt}
	sub.appendPeriods(now, MaxExpiresAt, 50, 33.81, 0)
	sub.appendPeriods(now, now.Add(monthlyPackDuration), 50, 0, 21)
	sub.appendPeriods(now, now.Add(monthlyPackDuration), 50, 0, 22)
	sub.QuotaPacks[2].Refunded = true
	repo := newSubscriptionUserSubRepoStub()
	repo.seed(sub)
	svc := NewSubscriptionService(nil, repo, nil, nil, nil)
	t.Cleanup(svc.Stop)
	require.ErrorIs(t, svc.RevokeSubscriptionPack(ctx, 1, SubscriptionPackKey(1, sub.QuotaPacks[2])), ErrSubscriptionPackChanged)
	require.NoError(t, svc.RevokeSubscriptionPack(ctx, 1, SubscriptionPackKey(1, sub.QuotaPacks[1])))
	got, err := repo.GetByID(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, MaxExpiresAt, got.ExpiresAt)
	require.Equal(t, 16.19, got.PackTotalsAt(now).RemainingUSD)
	require.Equal(t, 50.0, got.PackTotalsAt(now.Add(monthlyPackDuration)).RemainingUSD)
}

func TestSubscriptionPacksSpentNeverReset(t *testing.T) {
	now := time.Now()
	start := now.Add(-time.Hour)
	sub := &UserSubscription{ID: 7, Status: SubscriptionStatusActive, StartsAt: start, ExpiresAt: now.Add(monthlyPackDuration)}
	sub.appendPeriods(start, start.Add(monthlyPackDuration), 110, 110, 5)
	sub.appendPeriods(now, sub.ExpiresAt, 110, 110, 6)
	repo := &resetQuotaUserSubRepoStub{sub: sub}
	svc := newResetQuotaSvc(repo)
	_, err := svc.AdminResetQuota(context.Background(), 7, true, true, true)
	require.NoError(t, err)
	require.False(t, repo.resetMonthlyCalled)
	require.Zero(t, sub.PackTotalsAt(now).RemainingUSD)
	_, err = svc.ValidateAndCheckLimits(sub, &Group{})
	require.ErrorIs(t, err, ErrMonthlyLimitExceeded)
	sub.addQuotaPack(now, now, 110, 110, 7)
	require.Equal(t, 110.0, sub.PackTotalsAt(now).RemainingUSD)
	require.Equal(t, 110.0, sub.QuotaPacks[0].UsedUSD)
}

func TestSubscriptionPacksLongTermKeepsItsSchedule(t *testing.T) {
	now := time.Now()
	start := now.Add(-12 * 24 * time.Hour)
	sub := &UserSubscription{StartsAt: start, ExpiresAt: MaxExpiresAt, MonthlyWindowStart: &start, MonthlyUsageUSD: 17.88}
	sub.addQuotaPack(now, now, 50, 50, 13)
	require.Len(t, sub.QuotaPacks, 2)
	require.Equal(t, 82.12, sub.PackTotalsAt(now).RemainingUSD)
	require.Equal(t, 100.0, sub.PackTotalsAt(start.Add(monthlyPackDuration)).RemainingUSD)
	require.Equal(t, 50.0, sub.PackTotalsAt(now.Add(monthlyPackDuration)).RemainingUSD)
	require.Equal(t, MaxExpiresAt, sub.ExpiresAt)
}
