package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func IsManualPaymentOrder(order *dbent.PaymentOrder) bool {
	if order == nil {
		return false
	}
	if snapshot := psOrderProviderSnapshot(order); snapshot != nil {
		return snapshot.ProviderKey == payment.TypeManual
	}
	return psStringValue(order.ProviderKey) == payment.TypeManual
}

// ConfirmManualPayment is called only by the authenticated administrator endpoint.
// The transfer reference and recorded paid amount are required for reconciliation.
func (s *PaymentService) ConfirmManualPayment(ctx context.Context, orderID int64, tradeNo string, amount float64, operator string) error {
	tradeNo = strings.TrimSpace(tradeNo)
	if len(tradeNo) < 6 || len(tradeNo) > 128 {
		return infraerrors.BadRequest("INVALID_INPUT", "enter the receipt transaction number (6–128 characters)")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	order, err := tx.PaymentOrder.Get(ctx, orderID)
	if err != nil {
		return infraerrors.NotFound("NOT_FOUND", "order not found")
	}
	if !IsManualPaymentOrder(order) {
		return infraerrors.BadRequest("INVALID_STATUS", "only personal QR orders can be manually confirmed")
	}
	if !isSupportedPaymentOrderType(order.OrderType) {
		return infraerrors.BadRequest("INVALID_ORDER_TYPE", "unsupported order type")
	}
	if !isValidProviderAmount(amount) || math.Abs(amount-order.PayAmount) > 0.000001 {
		return infraerrors.BadRequest("INVALID_AMOUNT", "received amount must equal the order payment amount")
	}
	if order.PaidAt != nil {
		if order.PaymentTradeNo != tradeNo {
			return infraerrors.Conflict("INVALID_STATUS", "order was confirmed with a different transaction")
		}
		if order.Status == OrderStatusCompleted || psIsRefundStatus(order.Status) {
			return nil
		}
		if err := tx.Rollback(); err != nil {
			return err
		}
		return s.RetryFulfillment(ctx, orderID)
	}
	duplicate, err := tx.PaymentOrder.Query().Where(paymentorder.ProviderKeyEQ(payment.TypeManual), paymentorder.PaymentTypeEQ(order.PaymentType), paymentorder.PaymentTradeNoEQ(tradeNo), paymentorder.IDNEQ(orderID)).Exist(ctx)
	if err != nil {
		return err
	}
	if duplicate {
		return infraerrors.Conflict("DUPLICATE_RECEIPT", "this receipt transaction has already been used")
	}
	count, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(orderID), paymentorder.PaidAtIsNil(), paymentorder.StatusIn(OrderStatusPending, OrderStatusExpired, OrderStatusCancelled)).SetStatus(OrderStatusPaid).SetPaidAt(time.Now()).SetPaymentTradeNo(tradeNo).ClearFailedAt().ClearFailedReason().Save(ctx)
	if dbent.IsConstraintError(err) {
		return infraerrors.Conflict("DUPLICATE_RECEIPT", "receipt transaction already used")
	}
	if err != nil {
		return err
	}
	if count != 1 {
		return infraerrors.Conflict("INVALID_STATUS", "order status changed; reload before confirming")
	}
	detail, _ := json.Marshal(map[string]any{"transaction": tradeNo, "received_amount": amount, "previous_status": order.Status})
	_, err = tx.PaymentAuditLog.Create().SetOrderID(fmt.Sprint(orderID)).SetAction("MANUAL_PAYMENT_CONFIRMED").SetOperator(operator).SetDetail(string(detail)).Save(ctx)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return s.executeFulfillment(ctx, orderID)
}
