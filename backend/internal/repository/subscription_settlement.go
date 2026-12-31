package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/shopspring/decimal"
)

// Pin expiry evaluation to the same instant for the quote and the SQL debit.
var timedSubscriptionDebit = strings.Replace(updateSubscriptionUsageSQL, "statement_timestamp()", "$3::timestamptz", 1)

// The caller has claimed request IDs and passes private command copies. Read
// fresh grants under the same row lock as purchases, refunds and the final
// charge. A cached subscription is never authoritative for the remaining USD.
func settleSubscription(ctx context.Context, tx *sql.Tx, id int64, cmds []*service.UsageBillingCommand, results []*service.UsageBillingApplyResult) error {
	var meter *service.SubscriptionMeter
	var at time.Time
	for _, cmd := range cmds {
		if cmd.SubscriptionPricing == nil {
			continue
		}
		var packs, terms []byte
		err := tx.QueryRowContext(ctx, `SELECT quota_packs, rate_terms, statement_timestamp()
			FROM user_subscriptions WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&packs, &terms, &at)
		if errors.Is(err, sql.ErrNoRows) {
			return service.ErrSubscriptionNotFound
		}
		if err != nil {
			return err
		}
		var sub service.UserSubscription
		if len(packs) > 0 {
			if err = json.Unmarshal(packs, &sub.QuotaPacks); err != nil {
				return err
			}
		}
		if len(terms) > 0 {
			if err = json.Unmarshal(terms, &sub.RateTerms); err != nil {
				return err
			}
		}
		meter = sub.NewMeter(at)
		break
	}
	var sum decimal.Decimal
	for i, cmd := range cmds {
		if meter != nil {
			base, normal := cmd.SubscriptionCost, cmd.SubscriptionCost
			if p := cmd.SubscriptionPricing; p != nil {
				base, normal = p.Base, p.Normal
			}
			if math.IsNaN(base) || math.IsInf(base, 0) || math.IsNaN(normal) || math.IsInf(normal, 0) {
				return errUsageBillingBatchNonFiniteAmount
			}
			charged, parts := meter.Charge(base, normal)
			if p := cmd.SubscriptionPricing; p != nil && len(parts) > 0 {
				results[i].RateCharges = parts
				results[i].SubscriptionCharged = charged
				cmd.SubscriptionCost = charged
				if p.KeyQuota {
					cmd.APIKeyQuotaCost = charged
				}
				if p.KeyWindow {
					cmd.APIKeyRateLimitCost = charged
				}
			}
		}
		sum = sum.Add(decimal.NewFromFloat(cmd.SubscriptionCost))
	}
	if !sum.IsPositive() {
		return nil
	}
	if meter == nil {
		return incrementUsageBillingSubscription(ctx, tx, id, sum.InexactFloat64())
	}
	res, err := tx.ExecContext(ctx, timedSubscriptionDebit, sum, id, at)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return service.ErrSubscriptionNotFound
	}
	return err
}
