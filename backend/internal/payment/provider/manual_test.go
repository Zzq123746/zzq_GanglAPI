package provider

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

func TestManualCollectionDoesNotConfirmPaymentsOrCallUpstream(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	qr := "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	p, err := NewManualCollection("1", map[string]string{"alipayQRCode": qr})
	require.NoError(t, err)
	response, err := p.CreatePayment(context.Background(), payment.CreatePaymentRequest{OrderID: "test", PaymentType: payment.TypeAlipay, Amount: "10.00"})
	require.NoError(t, err)
	require.Equal(t, qr, response.QRCode)
	require.Empty(t, response.PayURL)
	status, err := p.QueryOrder(context.Background(), "fake-transaction")
	require.NoError(t, err)
	require.Equal(t, payment.ProviderStatusPending, status.Status)
	_, err = p.VerifyNotification(context.Background(), `{"status":"paid"}`, nil)
	require.Error(t, err)
	_, err = p.Refund(context.Background(), payment.RefundRequest{})
	require.Error(t, err)
	_, err = p.CreatePayment(context.Background(), payment.CreatePaymentRequest{PaymentType: payment.TypeWxpay})
	require.Error(t, err)
}
func TestManualCollectionRejectsUnsafeOrInvalidImages(t *testing.T) {
	for _, img := range []string{"javascript:alert(1)", "https://example.test/qr.png", "data:image/svg+xml;base64,PHN2Zz4=", "data:image/png;base64,YmFk"} {
		_, err := NewManualCollection("1", map[string]string{"alipayQRCode": img})
		require.Error(t, err)
	}
}

func TestManualCollectionUsesBundledOwnerImages(t *testing.T) {
	p, err := NewManualCollection("1", map[string]string{
		"alipayQRCode": "/payment-qr/alipay-collection.jpg",
		"wxpayQRCode":  "/payment-qr/wechat-collection.jpg",
	})
	require.NoError(t, err)
	for method, path := range manualCollectionDefaultImages {
		result, err := p.CreatePayment(context.Background(), payment.CreatePaymentRequest{PaymentType: method})
		require.NoError(t, err)
		require.Equal(t, path, result.QRCode)
	}
	_, err = NewManualCollection("1", map[string]string{"alipayQRCode": "//example.com/qr.jpg"})
	require.Error(t, err)
}
