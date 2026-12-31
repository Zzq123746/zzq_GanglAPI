package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const monthlyPackDuration = 30 * 24 * time.Hour

type SubscriptionQuotaPack = domain.SubscriptionQuotaPack

var ErrSubscriptionPackChanged = infraerrors.Conflict("SUBSCRIPTION_PACK_CHANGED", "subscription pack changed or no longer available")

// SubscriptionPackKey identifies the displayed grant independently of sort
// order and ongoing debits. Legacy grants may have no payment order ID.
func SubscriptionPackKey(subscriptionID int64, p SubscriptionQuotaPack) string {
	end := p.ExpiresAt
	if p.RenewUntil != nil {
		end = *p.RenewUntil
	}
	key := fmt.Sprintf("%d/%d/%d/%d/%g", subscriptionID, p.OrderID, p.StartsAt.UnixNano(), end.UnixNano(), p.AmountUSD)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
}

// RevokeSubscriptionPack only removes the selected grant. Keep the last
// grant on a soft-deleted row so restoring it preserves its usage and dates.
func (s *SubscriptionService) RevokeSubscriptionPack(ctx context.Context, subscriptionID int64, key string) error {
	var userID, groupID int64
	err := s.withSubscriptionUpdateTx(ctx, func(txCtx context.Context) error {
		sub, err := s.userSubRepo.GetByIDForUpdate(txCtx, subscriptionID)
		if err != nil {
			return err
		}
		now := s.now()
		if sub.Status != SubscriptionStatusActive || !now.Before(sub.ExpiresAt) {
			return ErrSubscriptionPackChanged
		}
		userID, groupID = sub.UserID, sub.GroupID
		target := -1
		var lastExpiry time.Time
		for i, p := range sub.QuotaPacks {
			end := p.ExpiresAt
			if p.RenewUntil != nil {
				end = *p.RenewUntil
			}
			if p.Refunded || !now.Before(end) {
				continue
			}
			if SubscriptionPackKey(sub.ID, p) == key {
				if target != -1 {
					return ErrSubscriptionPackChanged
				}
				target = i
			} else if end.After(lastExpiry) {
				lastExpiry = end
			}
		}
		if target == -1 {
			return ErrSubscriptionPackChanged
		}
		if lastExpiry.IsZero() {
			return s.userSubRepo.Delete(txCtx, sub.ID)
		}
		sub.QuotaPacks = slices.Delete(slices.Clone(sub.QuotaPacks), target, target+1)
		sub.ExpiresAt = lastExpiry
		return s.userSubRepo.Update(txCtx, sub)
	})
	if err != nil {
		return err
	}
	return s.invalidateSubscriptionCaches(userID, groupID)
}

// Pack totals are evaluated against the current time even for cached rows.
// The next change can be an expiry or a prepaid legacy period becoming active.
type SubscriptionPackTotals struct {
	AmountUSD    float64
	UsedUSD      float64
	RemainingUSD float64
	NextChange   time.Time
}

// CurrentPack evaluates a recurring legacy term without creating hundreds of
// future purchases for a long-lived admin grant. The charge SQL uses this
// same 720-hour anchor and persists the new window with its first debit.
func CurrentPack(p SubscriptionQuotaPack, now time.Time) SubscriptionQuotaPack {
	if p.RenewUntil != nil && now.Before(*p.RenewUntil) && !now.Before(p.ExpiresAt) {
		p.StartsAt = p.ExpiresAt.Add(now.Sub(p.ExpiresAt) / monthlyPackDuration * monthlyPackDuration)
		p.ExpiresAt = p.StartsAt.Add(monthlyPackDuration)
		if p.ExpiresAt.After(*p.RenewUntil) {
			p.ExpiresAt = *p.RenewUntil
		}
		p.UsedUSD = 0
	}
	return p
}

func (s *UserSubscription) PackTotalsAt(now time.Time) SubscriptionPackTotals {
	out := SubscriptionPackTotals{NextChange: s.ExpiresAt}
	if !now.Before(s.ExpiresAt) {
		return out
	}
	for _, p := range s.QuotaPacks {
		p = CurrentPack(p, now)
		if p.Refunded || !now.Before(p.ExpiresAt) {
			continue
		}
		if now.Before(p.StartsAt) {
			if p.StartsAt.Before(out.NextChange) {
				out.NextChange = p.StartsAt
			}
			continue
		}
		if p.ExpiresAt.Before(out.NextChange) {
			out.NextChange = p.ExpiresAt
		}
		out.AmountUSD += p.AmountUSD
		out.UsedUSD += min(p.UsedUSD, p.AmountUSD)
	}
	out.RemainingUSD = math.Max(0, math.Round((out.AmountUSD-out.UsedUSD)*1e10)/1e10)
	return out
}

// MonthlyQuota returns the current metering values without changing the
// group's per-plan price sheet or the raw accumulated cost.
func (s *UserSubscription) MonthlyQuota(group *Group, now time.Time) (used float64, limit *float64) {
	if len(s.QuotaPacks) > 0 {
		totals := s.PackTotalsAt(now)
		return totals.UsedUSD, &totals.AmountUSD
	}
	return s.MonthlyUsageUSD, group.MonthlyLimitUSD
}

func (s *UserSubscription) checkMonthlyAt(group *Group, additionalCost float64, now time.Time) bool {
	if len(s.QuotaPacks) > 0 {
		available := s.PackTotalsAt(now).RemainingUSD
		return available > 0 && additionalCost <= available
	}
	return !group.HasMonthlyLimit() || s.MonthlyUsageUSD+additionalCost <= *group.MonthlyLimitUSD
}

// preserveLegacyPeriods snapshots an existing, time-based term before adding
// the first independent pack. Future time-based entitlements keep their start
// dates. The first use anchor may be later than the purchase date.
func (s *UserSubscription) preserveLegacyPeriods(amount float64, now time.Time) {
	start := now
	used := s.MonthlyUsageUSD
	if s.MonthlyWindowStart != nil {
		start = s.windowResetAnchor(*s.MonthlyWindowStart)
		if current, ok := s.automaticWindowStartAt(s.MonthlyWindowStart, monthlyPackDuration, now); ok {
			start, used = current, 0
		}
	}
	s.appendPeriods(start, s.ExpiresAt, amount, used, 0)
}

func (s *UserSubscription) appendPeriods(start, end time.Time, amount, used float64, orderID int64) {
	if start.Before(end) {
		var renewUntil *time.Time
		if start.Add(monthlyPackDuration).Before(end) {
			renewUntil = &end
		}
		expiry := start.Add(monthlyPackDuration)
		if end.Before(expiry) {
			expiry = end
		}
		s.QuotaPacks = append(s.QuotaPacks, SubscriptionQuotaPack{
			OrderID: orderID, StartsAt: start, ExpiresAt: expiry, RenewUntil: renewUntil,
			AmountUSD: amount, UsedUSD: math.Min(amount, math.Max(0, used)),
		})
	}
}

func (s *UserSubscription) addQuotaPack(now, purchased time.Time, amount, legacyAmount float64, orderID int64) {
	if len(s.QuotaPacks) == 0 && s.ExpiresAt.After(now) && legacyAmount > 0 {
		s.preserveLegacyPeriods(legacyAmount, now)
	}
	// Keep spent packs until their expiry for the per-purchase display and refunds.
	s.QuotaPacks = slices.DeleteFunc(slices.Clone(s.QuotaPacks), func(p SubscriptionQuotaPack) bool {
		return !p.ExpiresAt.After(now) && (p.RenewUntil == nil || !p.RenewUntil.After(now))
	})
	expiry := purchased.Add(monthlyPackDuration)
	if expiry.After(MaxExpiresAt) {
		expiry = MaxExpiresAt
	}
	s.appendPeriods(purchased, expiry, amount, 0, orderID)
	if expiry.After(s.ExpiresAt) {
		s.ExpiresAt = expiry
	}
	slices.SortStableFunc(s.QuotaPacks, func(a, b SubscriptionQuotaPack) int {
		return a.ExpiresAt.Compare(b.ExpiresAt)
	})
}

// An explicit administrator time adjustment changes the outermost expiry.
// Shortening cannot resurrect a clipped pack on a later purchase.
func (s *UserSubscription) adjustPackExpiry(expiry time.Time) {
	s.QuotaPacks = slices.Clone(s.QuotaPacks)
	for i := range s.QuotaPacks {
		p := &s.QuotaPacks[i]
		if p.Refunded {
			continue
		}
		if p.RenewUntil != nil && (p.RenewUntil.After(expiry) || p.RenewUntil.Equal(s.ExpiresAt)) {
			p.RenewUntil = &expiry
		}
		if p.ExpiresAt.After(expiry) || p.ExpiresAt.Equal(s.ExpiresAt) {
			p.ExpiresAt = expiry
		}
	}
	s.ExpiresAt = expiry
}

// A refund removes only the corresponding order's grants. A failed gateway
// refund can restore the same remaining credit with its original expiry.
func (s *SubscriptionService) setPackRefunded(ctx context.Context, subID, orderID int64, refunded bool) error {
	var userID, groupID int64
	err := s.withSubscriptionUpdateTx(ctx, func(txCtx context.Context) error {
		sub, err := s.userSubRepo.GetByIDForUpdate(txCtx, subID)
		if err != nil {
			return err
		}
		userID, groupID = sub.UserID, sub.GroupID
		found := false
		sub.QuotaPacks = slices.Clone(sub.QuotaPacks)
		for i := range sub.QuotaPacks {
			if sub.QuotaPacks[i].OrderID == orderID && orderID > 0 {
				sub.QuotaPacks[i].Refunded = refunded
				found = true
			}
		}
		if !found {
			return nil // Already expired and pruned. Never deduct a different pack.
		}
		return s.userSubRepo.Update(txCtx, sub)
	})
	if err == nil {
		s.maybeInvalidateAssignmentCaches(userID, groupID, false)
	}
	return err
}

// grantQuotaPack never extends a previous grant. Payment fulfillment owns the
// outer transaction and the order-level idempotency audit.
func (s *SubscriptionService) grantQuotaPack(ctx context.Context, existing *UserSubscription, input *AssignSubscriptionInput, group *Group, amount float64) (*UserSubscription, bool, error) {
	var id int64
	err := s.withSubscriptionUpdateTx(ctx, func(txCtx context.Context) error {
		var sub *UserSubscription
		if existing != nil {
			var err error
			sub, err = s.userSubRepo.GetByIDForUpdate(txCtx, existing.ID)
			if err != nil {
				return err
			}
			id = sub.ID
			if input.orderID > 0 && hasPaymentSubscriptionOrderNote(sub.Notes, paymentSubscriptionOrderNote(input.orderID)) {
				return nil
			}
		}
		now := s.now()
		purchased := now
		if input.paidAt != nil && !input.paidAt.IsZero() && input.paidAt.Before(now) {
			purchased = *input.paidAt
		}
		if sub == nil {
			sub = &UserSubscription{UserID: input.UserID, GroupID: input.GroupID, AssignedAt: now, CreatedAt: now, UpdatedAt: now}
			if input.AssignedBy > 0 {
				sub.AssignedBy = &input.AssignedBy
			}
		}
		if !sub.ExpiresAt.After(now) {
			sub = renewedSubscriptionTerm(sub, "", purchased, purchased)
		}
		sub.Notes = appendSubscriptionNotes(sub.Notes, input.Notes)
		legacyAmount := amount
		if group.HasMonthlyLimit() {
			legacyAmount = *group.MonthlyLimitUSD
		}
		sub.addQuotaPack(now, purchased, amount, legacyAmount, input.orderID)
		if input.lockedRate > 0 && input.orderID > 0 {
			for i := range sub.QuotaPacks {
				if sub.QuotaPacks[i].OrderID == input.orderID {
					sub.QuotaPacks[i].LockedRate = input.lockedRate
				}
			}
		}
		if existing != nil {
			return s.userSubRepo.Update(txCtx, sub)
		}
		if err := s.userSubRepo.Create(txCtx, sub); err != nil {
			return err
		}
		id = sub.ID
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	sub, err := s.userSubRepo.GetByID(ctx, id)
	return sub, existing != nil, err
}
