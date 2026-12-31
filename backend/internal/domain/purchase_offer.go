package domain

import "time"

// PurchaseOffer uses instants, with an inclusive start and exclusive end.
// The admin form converts the last included Beijing minute to EndsAt.
type PurchaseOffer struct {
	Enabled  bool      `json:"enabled"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Rate     float64   `json:"rate"`
}

func (o *PurchaseOffer) Active(at time.Time) bool {
	return o != nil && o.Enabled && o.Rate > 0 && !at.Before(o.StartsAt) && at.Before(o.EndsAt)
}

type OrderOffer struct {
	PurchaseOffer
	StandardRate float64 `json:"standard_rate"`
	// A late confirmation must be reconciled against the receipt before granting.
	Verified *bool `json:"verified,omitempty"`
}

// RateTerm covers a time-only grant. Quota packs carry their own rate instead.
type RateTerm struct {
	OrderID  int64     `json:"order_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
	Rate     float64   `json:"rate"`
}

type RateCharge struct {
	OrderID    int64   `json:"order_id,omitempty"`
	Rate       float64 `json:"rate"`
	BaseUSD    float64 `json:"base_usd"`
	ChargedUSD float64 `json:"charged_usd"`
}
