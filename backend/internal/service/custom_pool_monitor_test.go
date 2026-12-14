//go:build unit

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
	"github.com/stretchr/testify/require"
)

type poolStoreStub struct {
	AccountRepository
	saved                             *PoolHistory
	scope                             []PoolMembers
	reads, increments, saves, touches int
}

func (s *poolStoreStub) ScopedPoolLoad(context.Context, time.Time, []PoolMembers) (map[string]PoolLoad, error) {
	return nil, nil
}

func (s *poolStoreStub) ScopedPoolMembers(context.Context) ([]PoolMembers, error) {
	return s.scope, nil
}
func (s *poolStoreStub) LoadPoolCache(context.Context, string) (*PoolHistory, error) {
	return s.saved, nil
}
func (s *poolStoreStub) TouchPoolCache(context.Context, string) error {
	s.touches++
	return nil
}
func (s *poolStoreStub) SavePoolCache(_ context.Context, _ string, h *PoolHistory) error {
	s.saved = h
	s.saves++
	return nil
}
func (s *poolStoreStub) DuePoolMonitors(context.Context) ([]adminaccess.Principal, error) {
	return []adminaccess.Principal{{KeyID: "disabled"}, {KeyID: "active", Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{Permissions: []string{"accounts.read", "accounts.stats.read"}}}}}}, nil
}
func poolWindow(m PoolMembers) *PoolHistory {
	now := timezone.Now()
	at := now.Add(-time.Duration(now.Minute()) * time.Minute).Truncate(time.Minute).Unix()
	p := PoolHistoryPlatform{Platform: m.Platform, Accounts: len(m.AccountIDs), AccountIDs: m.AccountIDs,
		Days:  []PoolHistoryDay{{Date: now.Format(time.DateOnly), Requests: 2}},
		Hours: []PoolHistoryHour{{At: at, Requests: 2, ActiveAccounts: 1}}}
	return &PoolHistory{Today: now.Format(time.DateOnly), Timezone: now.Location().String(), CurrentHour: at, Platforms: []PoolHistoryPlatform{p}}
}
func (s *poolStoreStub) ScopedPoolHistory(context.Context) (*PoolHistory, error) {
	s.reads++
	return poolWindow(s.scope[0]), nil
}
func (s *poolStoreStub) ScopedPoolToday(context.Context) (*PoolHistory, error) {
	s.increments++
	return poolWindow(s.scope[0]), nil
}

func TestPoolMonitorIncrementalScopeAndBackground(t *testing.T) {
	store := &poolStoreStub{scope: []PoolMembers{{Platform: "openai", AccountIDs: []int64{3}, Available: 1}}}
	svc := &adminServiceImpl{accountRepo: store}
	ctx := adminaccess.WithPrincipal(context.Background(), &adminaccess.Principal{KeyID: "active"})
	for range 3 {
		h, err := svc.ScopedPoolHistory(ctx)
		require.NoError(t, err)
		p := h.Platforms[0]
		require.Len(t, p.Hours, 1)
		require.Len(t, p.Days, 1)
		require.Equal(t, "empty", p.Forecast.Stage)
		require.Len(t, p.Reports, 3)
	}
	require.Equal(t, 1, store.reads)
	require.Equal(t, 2, store.increments)
	svc.poolMonitor.run(context.Background(), store)
	require.Equal(t, 1, store.touches)
	store.scope = []PoolMembers{{Platform: "openai", AccountIDs: []int64{3}, Failed: 1}}
	svc.poolMonitor.run(context.Background(), store)
	require.Equal(t, 4, store.saves)
	require.Equal(t, 1, store.saved.Platforms[0].Health.Failed)
	require.Equal(t, 2, store.increments)
	store.scope[0].AccountIDs = []int64{4}
	h, err := svc.ScopedPoolHistory(ctx)
	require.NoError(t, err)
	require.Equal(t, 2, store.reads)
	require.Equal(t, []int64{4}, h.Platforms[0].AccountIDs)
	_, err = svc.ScopedPoolHistory(context.Background())
	require.Error(t, err)
}

func TestPoolMonitorCalendarAndSignal(t *testing.T) {
	today := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	hours := []PoolHistoryHour{{At: today.Unix(), Requests: 4000}}
	for i := 0; i < 8; i++ {
		hours = append(hours, PoolHistoryHour{At: today.Unix() - 3600 - int64(i)*86400, Requests: 10, Tokens: 100})
	}
	reports := closedPoolPeriods(hours, today)
	require.EqualValues(t, 10, reports[0].Requests)
	require.EqualValues(t, 70, reports[1].Requests)
	require.EqualValues(t, 800, reports[2].Tokens)
	require.Equal(t, "2023-12-01", reports[2].Start)
	require.Empty(t, poolTrafficSignal(hours, today.Unix()))
	hours[1].Requests = 100
	require.Equal(t, "spike", poolTrafficSignal(hours, today.Unix()))
	require.Equal(t, "drop", poolTrafficSignal(hours[2:], today.Unix()))
}

func TestPoolMonitorBackfillsActivityOnce(t *testing.T) {
	member := PoolMembers{Platform: "openai", AccountIDs: []int64{7}, Available: 1}
	store := &poolStoreStub{scope: []PoolMembers{member}, saved: poolWindow(member)}
	store.saved.Platforms[0].Hours[0].ActiveAccounts = 0
	var monitor poolMonitor
	for range 2 {
		h, err := monitor.refresh(context.Background(), store, "key", false)
		require.NoError(t, err)
		require.Equal(t, 1, h.Platforms[0].Hours[0].ActiveAccounts)
	}
	require.Equal(t, 1, store.reads)
	require.Equal(t, 1, store.increments)
	p := &store.saved.Platforms[0]
	p.Hours = append(p.Hours, PoolHistoryHour{At: store.saved.CurrentHour - 29*86400, Requests: 1})
	require.False(t, missingPoolActivity(store.saved))
}
