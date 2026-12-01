package provider

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// ManualCollection displays the owner's uploaded receipt image. It never asserts payment success.
type ManualCollection struct{ images map[string]string }

var manualCollectionDefaultImages = map[string]string{
	payment.TypeAlipay: "/payment-qr/alipay-collection.jpg",
	payment.TypeWxpay:  "/payment-qr/wechat-collection.jpg",
}

func NewManualCollection(_ string, config map[string]string) (*ManualCollection, error) {
	images := make(map[string]string)
	for _, method := range []string{payment.TypeAlipay, payment.TypeWxpay} {
		image := strings.TrimSpace(config[method+"QRCode"])
		if image == "" {
			continue
		}
		if image == manualCollectionDefaultImages[method] {
			images[method] = image
			continue
		}
		header, encoded, ok := strings.Cut(image, ",")
		if !ok || len(encoded) > 2800000 {
			return nil, fmt.Errorf("%s receipt image must be PNG, JPEG or WebP and at most 2 MB", method)
		}
		switch header {
		case "data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64":
		default:
			return nil, fmt.Errorf("invalid receipt image format")
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(data) == 0 || len(data) > 2*1024*1024 || "data:"+http.DetectContentType(data)+";base64" != header {
			return nil, fmt.Errorf("invalid receipt image data")
		}
		images[method] = image
	}
	if len(images) == 0 {
		return nil, fmt.Errorf("upload at least one collection QR image")
	}
	return &ManualCollection{images: images}, nil
}
func (p *ManualCollection) Name() string        { return "Personal collection QR" }
func (p *ManualCollection) ProviderKey() string { return payment.TypeManual }
func (p *ManualCollection) SupportedTypes() []payment.PaymentType {
	types := []payment.PaymentType{}
	for _, method := range []string{payment.TypeAlipay, payment.TypeWxpay} {
		if p.images[method] != "" {
			types = append(types, method)
		}
	}
	return types
}
func (p *ManualCollection) CreatePayment(_ context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	image := p.images[payment.GetBasePaymentType(req.PaymentType)]
	if image == "" {
		return nil, fmt.Errorf("collection QR is not configured for %s", req.PaymentType)
	}
	return &payment.CreatePaymentResponse{QRCode: image, Currency: payment.DefaultPaymentCurrency}, nil
}
func (p *ManualCollection) QueryOrder(context.Context, string) (*payment.QueryOrderResponse, error) {
	return &payment.QueryOrderResponse{Status: payment.ProviderStatusPending}, nil
}
func (p *ManualCollection) VerifyNotification(context.Context, string, map[string]string) (*payment.PaymentNotification, error) {
	return nil, fmt.Errorf("manual collection requires administrator confirmation")
}
func (p *ManualCollection) Refund(context.Context, payment.RefundRequest) (*payment.RefundResponse, error) {
	return nil, fmt.Errorf("return funds in WeChat or Alipay and handle the balance adjustment manually")
}
