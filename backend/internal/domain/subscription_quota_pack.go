package domain

import "time"

// SubscriptionQuotaPack is a single grant, carried on the subscription row so
// payment, refund and metering all serialize on the same row lock.
type SubscriptionQuotaPack struct {
	LockedRate float64   `json:"locked_rate,omitempty"`
	OrderID    int64     `json:"order_id,omitempty"`
	StartsAt   time.Time `json:"starts_at"`
	ExpiresAt  time.Time `json:"expires_at"`
	// RenewUntil is only set for time-based terms predating the pack purchase.
	RenewUntil *time.Time `json:"renew_until,omitempty"`
	AmountUSD  float64    `json:"amount_usd"`
	UsedUSD    float64    `json:"used_usd"`
	Refunded   bool       `json:"refunded,omitempty"`
}
