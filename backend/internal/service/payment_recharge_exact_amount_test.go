//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestRechargeExactAmountOrders(t *testing.T) {
	for _, mode := range []string{RechargeBonusModeBonus, RechargeBonusModeDiscount} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			client := newPaymentConfigServiceTestClient(t)
			user, err := client.User.Create().SetEmail("exact-amount@example.test").SetPasswordHash("hash").SetUsername("exact-amount").Save(ctx)
			require.NoError(t, err)
			settings := &paymentConfigSettingRepoStub{values: map[string]string{
				SettingPaymentEnabled: "true", SettingPaymentVisibleMethodAlipaySource: "manual_alipay",
				SettingMaxPendingOrders: "100", SettingRechargeFeeRate: "2",
				SettingRechargeBonusMode:  mode,
				SettingRechargeBonusTiers: `[{"min_amount":100,"bonus_percent":10},{"min_amount":200,"bonus_percent":15},{"min_amount":500,"bonus_percent":20}]`,
			}}
			cfg := NewPaymentConfigService(client, settings, nil)
			_, err = cfg.CreateProviderInstance(ctx, CreateProviderInstanceRequest{ProviderKey: payment.TypeManual, Name: "Test collection", Enabled: true, SupportedTypes: []string{payment.TypeAlipay}, Config: map[string]string{"alipayQRCode": "/payment-qr/alipay-collection.jpg"}})
			require.NoError(t, err)
			userRepo := &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Username: user.Username, Status: payment.EntityStatusActive}}
			svc := NewPaymentService(client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(client, nil), nil, nil, cfg, userRepo, nil, nil)
			for _, tc := range []struct{ amount, bonus, credited, pay float64 }{
				{50, 0, 50, 51}, {99.99, 0, 99.99, 101.99},
				{100, 10, 110, 102}, {100.01, 0, 100.01, 102.02}, {150, 0, 150, 153},
				{199.99, 0, 199.99, 203.99}, {200, 30, 230, 204}, {200.01, 0, 200.01, 204.02}, {250, 0, 250, 255},
				{499.99, 0, 499.99, 509.99}, {500, 100, 600, 510}, {500.01, 0, 500.01, 510.02}, {600, 0, 600, 612},
			} {
				t.Run(fmt.Sprint(tc.amount), func(t *testing.T) {
					credited, pay := tc.credited, tc.pay
					if mode == RechargeBonusModeDiscount && tc.bonus > 0 {
						credited = tc.amount
						pay = map[float64]float64{100: 91.8, 200: 173.4, 500: 408}[tc.amount]
					}
					result, err := svc.CreateOrder(ctx, CreateOrderRequest{UserID: user.ID, Amount: tc.amount, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeBalance, SrcHost: "example.test"})
					require.NoError(t, err)
					require.InDelta(t, pay, result.PayAmount, 1e-9)
					require.Equal(t, credited, result.Amount)
					require.Equal(t, tc.bonus, result.BonusAmount)
					order, err := client.PaymentOrder.Get(ctx, result.OrderID)
					require.NoError(t, err)
					require.Equal(t, credited, order.Amount)
					require.Equal(t, tc.bonus, order.BonusAmount)
					require.Equal(t, OrderStatusPending, order.Status)
				})
			}
		})
	}
}
