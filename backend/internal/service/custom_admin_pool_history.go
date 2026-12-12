package service

import (
	"context"
	"errors"
	"time"
)

type PoolHistoryDay struct {
	Date     string `json:"date"`
	Requests int64  `json:"requests"`
	Tokens   int64  `json:"tokens"`
}

type PoolHistoryHour struct {
	At       int64 `json:"at"`
	Requests int64 `json:"requests"`
	Tokens   int64 `json:"tokens"`
}

type PoolHistoryPlatform struct {
	Platform   string            `json:"platform"`
	Accounts   int               `json:"accounts"`
	AccountIDs []int64           `json:"account_ids"`
	Days       []PoolHistoryDay  `json:"days"`
	Hours      []PoolHistoryHour `json:"hours"`
}

type PoolHistory struct {
	Start       string                `json:"start"`
	Today       string                `json:"today"`
	Timezone    string                `json:"timezone"`
	CurrentHour int64                 `json:"current_hour"`
	Platforms   []PoolHistoryPlatform `json:"platforms"`
}

type ScopedPoolHistoryReader interface {
	ScopedPoolHistory(context.Context) (*PoolHistory, error)
}

func (s *adminServiceImpl) ScopedPoolHistory(ctx context.Context) (*PoolHistory, error) {
	reader, ok := s.accountRepo.(ScopedPoolHistoryReader)
	if !ok {
		return nil, errors.New("号池统计服务不可用")
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return reader.ScopedPoolHistory(ctx)
}
