package service

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/usersubscription"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const packRefundWindow = 168 * time.Hour

var errPackRefund = infraerrors.Conflict("PACK_REFUND_UNAVAILABLE", "套餐产生任何额度消耗后不可退款，仅限付款未满 7 天且从未使用的订阅订单")

func isPaidPack(o *dbent.PaymentOrder) bool {
	return o != nil && o.OrderType == payment.OrderTypeSubscription && o.SubscriptionQuotaUsd != nil && o.SubscriptionGroupID != nil
}

func inPackRefundWindow(o *dbent.PaymentOrder, now time.Time) bool {
	return isPaidPack(o) && o.PaidAt != nil && o.PayAmount > 0 && now.Before(o.PaidAt.Add(packRefundWindow)) && o.Status == OrderStatusCompleted
}

// List eligibility is only a hint. A request repeats both checks under locks.
func (s *PaymentService) RefundablePacks(ctx context.Context, uid int64, orders []*dbent.PaymentOrder) (map[int64]bool, error) {
	eligible := make(map[int64]bool)
	now := time.Now()
	for _, o := range orders {
		if o.UserID == uid && inPackRefundWindow(o, now) {
			eligible[o.ID] = false
		}
	}
	if len(eligible) == 0 {
		return eligible, nil
	}
	subs, err := s.entClient.UserSubscription.Query().Where(usersubscription.UserIDEQ(uid)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, sub := range subs {
		for _, p := range sub.QuotaPacks {
			if _, ok := eligible[p.OrderID]; ok && p.UsedUSD == 0 && !p.Refunded {
				eligible[p.OrderID] = true
			}
		}
	}
	return eligible, nil
}

func (s *PaymentService) CancelPackRefund(ctx context.Context, id, owner int64, operator string) error {
	return s.changePackRefund(ctx, id, owner, OrderStatusCompleted, operator, "")
}

// changePackRefund atomically freezes the same JSON item used by both billing
// paths. A timely request remains valid while waiting for administrator review.
func (s *PaymentService) changePackRefund(ctx context.Context, id, owner int64, status, operator, reason string) error {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	o, err := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(id)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if !isPaidPack(o) || (owner != 0 && o.UserID != owner) {
		return errPackRefund
	}
	now := time.Now()
	update := tx.PaymentOrder.UpdateOneID(id).SetStatus(status)
	action := "REFUND_REQUESTED"
	switch status {
	case OrderStatusRefundRequested:
		if !inPackRefundWindow(o, now) {
			return errPackRefund
		}
		update.SetRefundRequestedAt(now).SetRefundRequestedBy(strconv.FormatInt(owner, 10)).SetRefundRequestReason(strings.TrimSpace(reason)).SetRefundAmount(o.Amount)
	case OrderStatusCompleted:
		if o.Status != OrderStatusRefundRequested && (owner != 0 || o.Status != OrderStatusRefundFailed) {
			return errPackRefund
		}
		action = "SUBSCRIPTION_REFUND_CLOSED"
		update.ClearRefundRequestedAt().ClearRefundRequestedBy().ClearRefundRequestReason().SetRefundAmount(0)
	case OrderStatusRefunding, OrderStatusRefunded:
		if status == OrderStatusRefunded && (!IsManualPaymentOrder(o) || o.Status != OrderStatusRefundRequested || len(strings.TrimSpace(reason)) < 6) {
			return errPackRefund
		}
		if !inPackRefundWindow(o, now) && o.Status != OrderStatusRefundRequested && o.Status != OrderStatusRefundFailed {
			return errPackRefund
		}
		if o.Status == OrderStatusRefundRequested && (o.PaidAt == nil || o.RefundRequestedAt == nil || !o.RefundRequestedAt.Before(o.PaidAt.Add(packRefundWindow))) {
			return errPackRefund
		}
		action = "SUBSCRIPTION_REFUND_PROCESSING"
		if status == OrderStatusRefunded {
			action = "MANUAL_SUBSCRIPTION_REFUNDED"
			update.SetRefundAmount(o.Amount).SetRefundAt(now).SetRefundReason(reason)
		}
	default:
		return errPackRefund
	}
	sub, err := tx.UserSubscription.Query().Where(usersubscription.UserIDEQ(o.UserID), usersubscription.GroupIDEQ(*o.SubscriptionGroupID)).ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	found := false
	for i, p := range sub.QuotaPacks {
		if p.OrderID != id {
			continue
		}
		if p.UsedUSD > 0 || found || (o.Status == OrderStatusCompleted && p.Refunded) {
			return errPackRefund
		}
		sub.QuotaPacks[i].Refunded = status != OrderStatusCompleted
		found = true
	}
	if !found {
		return errPackRefund
	}
	if err = tx.UserSubscription.UpdateOneID(sub.ID).SetQuotaPacks(sub.QuotaPacks).Exec(ctx); err != nil {
		return err
	}
	if err = update.Exec(ctx); err != nil {
		return err
	}
	// A user may withdraw a request and reapply. The legacy ledger has a
	// unique (order_id,action) index, so keep each transition separately.
	event := refundAuditAction(o, action)
	detail, err := json.Marshal(map[string]string{"reason": reason})
	if err != nil {
		return err
	}
	if err = tx.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(id, 10)).SetAction(event).SetOperator(operator).SetDetail(string(detail)).Exec(ctx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	// The transition has committed. A cache outage must not strand an order
	// in REFUNDING before the provider call.
	if err := s.subscriptionSvc.invalidateSubscriptionCaches(o.UserID, sub.GroupID); err != nil {
		slog.Warn("invalidate subscription after refund transition", "order", id, "error", err)
	}
	return nil
}

func refundAuditAction(o *dbent.PaymentOrder, action string) string {
	if isPaidPack(o) {
		return action + "_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return action
}

// Records an actual offline reversal. No request is sent to the QR provider.
func (s *PaymentService) RecordManualPackRefund(ctx context.Context, id int64, operator, receipt string) error {
	return s.changePackRefund(ctx, id, 0, OrderStatusRefunded, operator, receipt)
}
