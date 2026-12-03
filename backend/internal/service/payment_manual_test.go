//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestManualPaymentConfirmationRequiresExactReceiptAndCreditsOnce(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	_, indexErr := client.ExecContext(ctx, "CREATE UNIQUE INDEX IF NOT EXISTS payment_orders_manual_receipt_unique ON payment_orders(payment_type, payment_trade_no) WHERE provider_key='manual' AND payment_trade_no<>''")
	require.NoError(t, indexErr)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPending, time.Now())
	order, err := client.PaymentOrder.UpdateOneID(order.ID).SetProviderKey(payment.TypeManual).SetOrderType(payment.OrderTypeBalance).ClearPaidAt().SetPaymentTradeNo("").ClearPlanID().ClearSubscriptionGroupID().ClearSubscriptionDays().Save(ctx)
	require.NoError(t, err)
	credited := 0.0
	userRepo := &mockUserRepo{getByIDUser: &User{ID: order.UserID}}
	userRepo.updateBalanceFn = func(_ context.Context, _ int64, amount float64) error { credited += amount; return nil }
	redeem := NewRedeemService(&paymentFulfillmentRedeemRepo{}, userRepo, nil, &paymentFulfillmentRedeemCacheStub{}, nil, client, nil, nil)
	svc := &PaymentService{entClient: client, userRepo: userRepo, redeemService: redeem}
	require.Error(t, svc.ConfirmManualPayment(ctx, order.ID, "receipt-123", order.PayAmount-.01, "admin:1"))
	pending, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Nil(t, pending.PaidAt)
	require.Zero(t, credited)
	require.Error(t, svc.HandlePaymentNotification(ctx, &payment.PaymentNotification{OrderID: order.OutTradeNo, TradeNo: "fake-receipt", Status: payment.NotificationStatusSuccess, Amount: order.PayAmount}, payment.TypeManual))
	require.Zero(t, credited)
	require.NoError(t, svc.ConfirmManualPayment(ctx, order.ID, "receipt-123", order.PayAmount, "admin:1"))
	require.Equal(t, order.Amount, credited)
	require.NoError(t, svc.ConfirmManualPayment(ctx, order.ID, "receipt-123", order.PayAmount, "admin:1"))
	require.Equal(t, order.Amount, credited)
	confirmed, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusCompleted, confirmed.Status)
	logs, err := client.PaymentAuditLog.Query().Where(paymentauditlog.ActionEQ("MANUAL_PAYMENT_CONFIRMED")).All(ctx)
	require.NoError(t, err)
	require.Len(t, logs, 1)
	require.Equal(t, "admin:1", logs[0].Operator)
	duplicate := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPending, time.Now())
	_, err = client.PaymentOrder.UpdateOneID(duplicate.ID).SetProviderKey(payment.TypeManual).ClearPaidAt().SetPaymentTradeNo("").Save(ctx)
	require.NoError(t, err)
	require.Error(t, svc.ConfirmManualPayment(ctx, duplicate.ID, "receipt-123", duplicate.PayAmount, "admin:1"))
	require.Equal(t, order.Amount, credited)
}

func TestManualPaymentRejectsGatewayOrders(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusPending, time.Now())
	svc := &PaymentService{entClient: client}
	require.Error(t, svc.ConfirmManualPayment(ctx, order.ID, "receipt-123", order.PayAmount, "admin:1"))
}

func TestManualVisibleMethodsAndConfiguredImages(t *testing.T) {
	require.Equal(t, "manual_alipay", NormalizeVisibleMethodSource("alipay", "manual"))
	require.Equal(t, "manual_wxpay", NormalizeVisibleMethodSource("wxpay", "manual"))
	require.Empty(t, NormalizeVisibleMethodSource("alipay", "manual_wxpay"))
	key, ok := VisibleMethodProviderKeyForSource("alipay", "manual_alipay")
	require.True(t, ok)
	require.Equal(t, payment.TypeManual, key)
	require.Equal(t, []string{"alipay", "wxpay"}, enabledVisibleMethodsForProvider(payment.TypeManual, "alipay,wxpay"))
	require.Error(t, validateManualPaymentMethods(map[string]string{"alipayQRCode": "image"}, "alipay,wxpay"))
	require.Error(t, validateManualPaymentMethods(map[string]string{}, ""))
	require.NoError(t, validateManualPaymentMethods(map[string]string{"alipayQRCode": "image"}, "alipay"))
}

func TestManualPaymentSubscriptionConfirmationAndReplay(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	ensurePaymentAuditOrderActionUniqueIndex(t, ctx, client)
	order := createPaymentFulfillmentSubscriptionOrder(t, ctx, client, OrderStatusExpired, time.Now())
	_, err := client.PaymentOrder.UpdateOneID(order.ID).SetProviderKey(payment.TypeManual).ClearPaidAt().SetPaymentTradeNo("").Save(ctx)
	require.NoError(t, err)
	subRepo := newSubscriptionUserSubRepoStub()
	groupRepo := &subscriptionGroupRepoStub{group: &Group{ID: 7, Status: payment.EntityStatusActive, SubscriptionType: SubscriptionTypeSubscription}}
	svc := &PaymentService{entClient: client, groupRepo: groupRepo, subscriptionSvc: NewSubscriptionService(groupRepo, subRepo, nil, nil, nil)}
	require.NoError(t, svc.ConfirmManualPayment(ctx, order.ID, "subscription-receipt", order.PayAmount, "admin:2"))
	sub, err := subRepo.GetByUserIDAndGroupID(ctx, order.UserID, 7)
	require.NoError(t, err)
	expires := sub.ExpiresAt
	require.True(t, expires.After(time.Now().Add(29*24*time.Hour)))
	require.NoError(t, svc.ConfirmManualPayment(ctx, order.ID, "subscription-receipt", order.PayAmount, "admin:2"))
	assertPaymentSubscriptionExpiry(t, subRepo, order, expires)
}

func TestManualOrderCreationPersistsOriginalImageAndStaysPending(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user, err := client.User.Create().SetEmail("manual-create@example.test").SetPasswordHash("hash").SetUsername("manual-user").Save(ctx)
	require.NoError(t, err)
	var imageData bytes.Buffer
	require.NoError(t, png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	qr := "data:image/png;base64," + base64.StdEncoding.EncodeToString(imageData.Bytes())
	cfg := &PaymentConfig{Enabled: true, OrderTimeoutMin: 30, MaxPendingOrders: 5}
	sel := &payment.InstanceSelection{InstanceID: "1", ProviderKey: payment.TypeManual, SupportedTypes: "alipay", Config: map[string]string{"alipayQRCode": qr}}
	request := CreateOrderRequest{UserID: user.ID, Amount: 50, PaymentType: payment.TypeAlipay, OrderType: payment.OrderTypeBalance, SrcHost: "example.test"}
	svc := &PaymentService{entClient: client}
	order, err := svc.createOrderInTx(ctx, request, &User{ID: user.ID, Email: user.Email, Username: user.Username}, nil, cfg, 50, 50, 0, 50, 0, sel)
	require.NoError(t, err)
	result, err := svc.invokeProvider(ctx, order, request, cfg, 50, "50.00", 50, nil, sel)
	require.NoError(t, err)
	require.Equal(t, "manual", result.PaymentMode)
	require.Equal(t, qr, result.QRCode)
	require.Empty(t, result.PayURL)
	require.Empty(t, result.ClientSecret)
	saved, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, OrderStatusPending, saved.Status)
	require.Nil(t, saved.PaidAt)
	require.Equal(t, qr, *saved.QrCode)
	require.True(t, IsManualPaymentOrder(saved))
}

func TestManualCheckoutUsesCollectionInsteadOfExistingGateway(t *testing.T) {
	ctx := context.Background()
	client := newPaymentConfigServiceTestClient(t)
	user, err := client.User.Create().SetEmail("manual-checkout@example.test").SetPasswordHash("hash").SetUsername("manual-checkout").Save(ctx)
	require.NoError(t, err)
	// An existing gateway must never receive the new personal-QR checkout.
	_, err = client.PaymentProviderInstance.Create().SetName("Old gateway").SetProviderKey(payment.TypeAlipay).SetConfig("{}").SetSupportedTypes("alipay").SetEnabled(true).Save(ctx)
	require.NoError(t, err)
	settings := &paymentConfigSettingRepoStub{values: map[string]string{
		SettingPaymentEnabled: "true", SettingPaymentVisibleMethodAlipaySource: "manual_alipay", SettingPaymentVisibleMethodWxpaySource: "manual_wxpay",
	}}
	cfg := NewPaymentConfigService(client, settings, nil)
	instance, err := cfg.CreateProviderInstance(ctx, CreateProviderInstanceRequest{ProviderKey: payment.TypeManual, Name: "Personal collection", Enabled: true, SupportedTypes: []string{payment.TypeAlipay, payment.TypeWxpay}, Config: map[string]string{
		"alipayQRCode": "/payment-qr/alipay-collection.jpg", "wxpayQRCode": "/payment-qr/wechat-collection.jpg",
	}})
	require.NoError(t, err)
	require.Equal(t, "manual", instance.PaymentMode)
	limits, err := cfg.GetAvailableMethodLimits(ctx)
	require.NoError(t, err)
	require.Contains(t, limits.Methods, payment.TypeAlipay)
	require.Contains(t, limits.Methods, payment.TypeWxpay)
	userRepo := &mockUserRepo{getByIDUser: &User{ID: user.ID, Email: user.Email, Username: user.Username, Status: payment.EntityStatusActive}}
	svc := NewPaymentService(client, payment.NewRegistry(), payment.NewDefaultLoadBalancer(client, nil), nil, nil, cfg, userRepo, nil, nil)
	for _, method := range []string{payment.TypeAlipay, payment.TypeWxpay} {
		result, err := svc.CreateOrder(ctx, CreateOrderRequest{UserID: user.ID, Amount: 50, PaymentType: method, OrderType: payment.OrderTypeBalance, SrcHost: "example.test", IsMobile: true})
		require.NoError(t, err)
		require.Regexp(t, `^ganglapi_[0-9]{8}[A-Za-z0-9]{8}$`, result.OutTradeNo)
		require.Equal(t, "manual", result.PaymentMode)
		require.Empty(t, result.PayURL)
		require.Equal(t, 50.0, result.PayAmount)
		require.Contains(t, result.QRCode, "/payment-qr/")
		order, err := client.PaymentOrder.Get(ctx, result.OrderID)
		require.NoError(t, err)
		require.Equal(t, result.OutTradeNo, order.OutTradeNo)
		verified, err := svc.VerifyOrderByOutTradeNo(ctx, result.OutTradeNo, user.ID)
		require.NoError(t, err)
		require.Equal(t, order.ID, verified.ID)
		require.Equal(t, payment.TypeManual, *order.ProviderKey)
		require.Equal(t, OrderStatusPending, order.Status)
	}
}
