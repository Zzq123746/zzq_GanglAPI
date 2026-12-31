package service

import (
	"slices"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/shopspring/decimal"
)

type RateCharge = domain.RateCharge

// Charge order matches gangl_charge_quota_packs, including stable ties. Never
// mutate cached grants when deriving the rate for the next request.
func (s *UserSubscription) spendingPacks(at time.Time) []SubscriptionQuotaPack {
	packs := make([]SubscriptionQuotaPack, 0, len(s.QuotaPacks))
	for _, grant := range s.QuotaPacks {
		p := CurrentPack(grant, at)
		if p.Refunded || at.Before(p.StartsAt) || !at.Before(p.ExpiresAt) || p.UsedUSD >= p.AmountUSD {
			continue
		}
		if p.OrderID == 0 && p.LockedRate == 0 {
			p.LockedRate = s.termRate(at).Rate
		}
		packs = append(packs, p)
	}
	slices.SortStableFunc(packs, func(a, b SubscriptionQuotaPack) int {
		if (a.UsedUSD > 0) != (b.UsedUSD > 0) {
			if a.UsedUSD > 0 {
				return -1
			}
			return 1
		}
		return a.ExpiresAt.Compare(b.ExpiresAt)
	})
	return packs
}

func (s *UserSubscription) termRate(at time.Time) domain.RateTerm {
	for _, term := range s.RateTerms {
		if !at.Before(term.StartsAt) && at.Before(term.EndsAt) {
			return term
		}
	}
	return domain.RateTerm{}
}

func (s *UserSubscription) CurrentLockedRate(at time.Time) float64 {
	if s == nil || !at.Before(s.ExpiresAt) || s.Status != SubscriptionStatusActive {
		return 0
	}
	if len(s.QuotaPacks) == 0 {
		return s.termRate(at).Rate
	}
	if ps := s.spendingPacks(at); len(ps) > 0 {
		return ps[0].LockedRate
	}
	return 0
}

// SubscriptionMeter lives only inside a single settlement transaction. Its
// remaining amounts advance between commands of the same coalesced batch.
type SubscriptionMeter struct {
	packs []meterGrant
}
type meterGrant struct {
	term    bool
	orderID int64
	rate    float64
	left    decimal.Decimal
}

func (s *UserSubscription) NewMeter(at time.Time) *SubscriptionMeter {
	m := new(SubscriptionMeter)
	if len(s.QuotaPacks) == 0 {
		if term := s.termRate(at); term.Rate > 0 {
			m.packs = []meterGrant{{term: true, orderID: term.OrderID, rate: term.Rate}}
		}
		return m
	}
	for _, p := range s.spendingPacks(at) {
		m.packs = append(m.packs, meterGrant{orderID: p.OrderID, rate: p.LockedRate, left: decimal.NewFromFloat(p.AmountUSD).Sub(decimal.NewFromFloat(p.UsedUSD))})
	}
	return m
}

// Charge starts with unscaled spend, never a previously discounted amount.
// Keep the normal path's calculated amount (including its existing pricing
// rules) when no discounted grant is touched. At the final grant retain the
// existing overrun policy: log the entire request, cap prepaid use in SQL.
func (m *SubscriptionMeter) Charge(base, normal float64) (float64, []RateCharge) {
	if base <= 0 || len(m.packs) == 0 {
		return normal, nil
	}
	pending := decimal.NewFromFloat(base)
	normalRate := decimal.NewFromFloat(normal).DivRound(pending, 24)
	var details []RateCharge
	var total decimal.Decimal
	hasOffer := false
	for len(m.packs) > 0 && pending.IsPositive() {
		g := &m.packs[0]
		rate := normalRate
		if g.rate > 0 {
			rate = decimal.NewFromFloat(g.rate)
			hasOffer = true
		}
		spend := pending
		amount := pending.Mul(rate).Round(UsageBillingMonetaryScale)
		if len(m.packs) > 1 && amount.GreaterThan(g.left) {
			amount = g.left
			spend = amount.DivRound(rate, 24)
		}
		details = append(details, RateCharge{OrderID: g.orderID, Rate: rate.InexactFloat64(), BaseUSD: spend.InexactFloat64(), ChargedUSD: amount.InexactFloat64()})
		total = total.Add(amount)
		pending = pending.Sub(spend)
		g.left = g.left.Sub(amount)
		if !g.term && !g.left.IsPositive() {
			m.packs = m.packs[1:]
		}
	}
	if !hasOffer {
		return normal, nil
	}
	return total.Round(UsageBillingMonetaryScale).InexactFloat64(), details
}
