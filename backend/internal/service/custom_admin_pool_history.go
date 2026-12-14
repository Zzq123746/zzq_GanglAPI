package service

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
)

type PoolHistoryDay struct {
	Date     string `json:"date"`
	Requests int64  `json:"requests"`
	Tokens   int64  `json:"tokens"`
}

type PoolHistoryHour struct {
	ActiveAccounts int   `json:"active_accounts,omitempty"` // Distinct accounts with recorded usage in this hour.
	At             int64 `json:"at"`
	Requests       int64 `json:"requests"`
	Tokens         int64 `json:"tokens"`
}

type PoolHistoryPlatform struct {
	Platform    string            `json:"platform"`
	Accounts    int               `json:"accounts"`
	AccountIDs  []int64           `json:"account_ids"`
	Days        []PoolHistoryDay  `json:"days"`
	Hours       []PoolHistoryHour `json:"hours"`
	Forecast    *PoolForecast     `json:"forecast,omitempty"`
	Health      *PoolMembers      `json:"health,omitempty"`
	Reports     []PoolPeriod      `json:"reports,omitempty"`
	TokenReport *PoolTokenReport  `json:"token_report,omitempty"`
	Anomaly     string            `json:"anomaly,omitempty"`
}

type PoolHistory struct {
	Start       string                `json:"start"`
	Today       string                `json:"today"`
	Timezone    string                `json:"timezone"`
	CurrentHour int64                 `json:"current_hour"`
	Platforms   []PoolHistoryPlatform `json:"platforms"`
	SampledAt   int64                 `json:"sampled_at,omitempty"`
}

type ScopedPoolHistoryReader interface {
	ScopedPoolHistory(context.Context) (*PoolHistory, error)
}

func (s *adminServiceImpl) ScopedPoolHistory(ctx context.Context) (*PoolHistory, error) {
	reader, ok := s.accountRepo.(poolMonitorStore)
	principal := adminaccess.RestrictedFromContext(ctx)
	if !ok || principal == nil || principal.KeyID == "" {
		return nil, errors.New("号池统计服务不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return s.poolMonitor.refresh(ctx, reader, principal.KeyID, false)
}
