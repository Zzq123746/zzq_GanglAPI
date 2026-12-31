package service

import (
	"context"
	"math"
	"strconv"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

func (g *Group) configurePurchaseOffer(input *PurchaseOffer) error {
	if input != nil {
		g.PurchaseOffer = input
	}
	o := g.PurchaseOffer
	if o == nil || !o.Enabled || !g.IsSubscriptionType() {
		g.PurchaseOffer = nil
		return nil
	}
	if o.StartsAt.IsZero() || !o.EndsAt.After(o.StartsAt) || math.IsNaN(o.Rate) || o.Rate < 0.001 || o.Rate >= g.RateMultiplier {
		return infraerrors.BadRequest("INVALID_PURCHASE_OFFER", "purchase offer needs a valid time range and a rate below the normal rate")
	}
	return nil
}

// Only the actual receipt time establishes eligibility after the local deadline.
// The gateway callback time and the time of manual confirmation may both lag.
func NeedsOfferReview(o *dbent.PaymentOrder) bool {
	return o != nil && o.OrderOffer != nil && o.OrderOffer.Verified == nil && o.PaidAt != nil && o.PaidAt.After(o.ExpiresAt)
}

func orderLockedRate(o *dbent.PaymentOrder) float64 {
	if o.OrderOffer == nil || NeedsOfferReview(o) || (o.OrderOffer.Verified != nil && !*o.OrderOffer.Verified) {
		return 0
	}
	return o.OrderOffer.Rate
}

// ReviewOrderOffer records one irreversible decision on a paid, unfulfilled order.
// The normal retry path then grants the same order under its fulfillment lease.
func (s *PaymentService) ReviewOrderOffer(ctx context.Context, id int64, paidOnTime bool, operator string) error {
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(id))
	o, err := q.ForUpdate().Only(ctx)
	if err != nil {
		return err
	}
	if !NeedsOfferReview(o) || (o.Status != OrderStatusFailed && o.Status != OrderStatusPaid) {
		return infraerrors.Conflict("ORDER_OFFER_CHANGED", "order no longer awaiting an offer review")
	}
	o.OrderOffer.Verified = &paidOnTime
	if err := tx.PaymentOrder.UpdateOne(o).SetOrderOffer(o.OrderOffer).Exec(ctx); err != nil {
		return err
	}
	if err := tx.PaymentAuditLog.Create().SetOrderID(strconv.FormatInt(id, 10)).SetAction("PURCHASE_OFFER_REVIEW").SetOperator(operator).SetDetail(`{"paid_on_time":` + strconv.FormatBool(paidOnTime) + `}`).Exec(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *UserSubscription) addRateTerm(id int64, rate float64, start, end time.Time) {
	if rate > 0 && start.Before(end) {
		s.RateTerms = append(s.RateTerms, domain.RateTerm{OrderID: id, Rate: rate, StartsAt: start, EndsAt: end})
	}
}
