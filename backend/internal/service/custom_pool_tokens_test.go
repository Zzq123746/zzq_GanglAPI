//go:build unit

package service

import (
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestPoolMonitorIndividualTokenBudgets(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	at := now.Unix()
	sample := PoolTokenSample{Observed: now, FiveReset: now.Add(2 * time.Hour), WeekReset: now.Add(3 * time.Hour), FivePercent: 40, WeekPercent: 73, FiveUsed: 1300000, WeekUsed: 31300000, After: 100}
	other := sample
	other.WeekUsed = 7300
	other.After = 0
	empty := other
	empty.WeekPercent = 100
	stale := other
	stale.Observed = now.Add(-16 * time.Minute)
	load := PoolLoad{Samples: map[int64]PoolTokenSample{1: sample, 2: other, 3: empty, 4: stale}}
	m := PoolMembers{Supply: []PoolSupply{{ID: 1}, {ID: 2}, {ID: 3, Ready: at + 1200}, {ID: 4}}}
	report := assessPoolTokens(now, at, m, load, nil)
	require.Equal(t, 4, report.Known)
	require.Equal(t, 4, report.Eligible)
	require.Equal(t, "history", report.Inventory[3].Source)
	require.EqualValues(t, 1949900+2700*2, report.Remaining)
	require.EqualValues(t, at+3*3600, report.NextRecovery)
	require.Equal(t, 1, report.Waiting)
}

func TestPoolMonitorRecoveryDoesNotEraseEarlierShortage(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	at := now.Unix()
	sample := PoolTokenSample{Observed: now, FiveReset: now.Add(2 * time.Hour), WeekReset: now.Add(3 * time.Hour), FivePercent: 50, WeekPercent: 50, FiveUsed: 1000, WeekUsed: 2000}
	load := PoolLoad{Ten: 100, Hour: 600, Samples: map[int64]PoolTokenSample{1: sample}}
	m := PoolMembers{Supply: []PoolSupply{{ID: 1, Ready: at + 900}}}
	f := &PoolForecast{Tokens: PoolForecastMetric{P50: make([]int64, 24), P90: make([]int64, 24)}}
	f.Tokens.P90[0] = 6000
	r := assessPoolTokens(now, at, m, load, f)
	require.EqualValues(t, 0, r.Remaining)
	require.EqualValues(t, 1000, r.WaitingTokens)
	require.EqualValues(t, 100, r.Typical[0].Gap)
	require.EqualValues(t, 50, r.Typical[1].Gap)
	require.Zero(t, r.Typical[2].Gap)
	require.EqualValues(t, 100, r.Delayed[2].Gap)
	require.Positive(t, r.High[6].Gap)
	require.EqualValues(t, 1550, r.Typical[11].Remaining)
	require.EqualValues(t, 2000, r.Typical[17].Remaining)
}

func TestPoolMonitorCompleteInventory(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	at := now.Unix()
	sample := PoolTokenSample{Observed: now, FiveReset: now.Add(time.Hour), WeekReset: now.Add(48 * time.Hour), FivePercent: 50, WeekPercent: 50, FiveUsed: 500, WeekUsed: 5000}
	load := PoolLoad{Samples: map[int64]PoolTokenSample{}, Usage: map[int64]PoolWindowUsage{}, Shared: map[int64]bool{17: true}}
	m := PoolMembers{Platform: "openai"}
	for id := int64(1); id <= 17; id++ {
		m.AccountIDs = append(m.AccountIDs, id)
		if id <= 15 || id == 17 {
			m.Supply = append(m.Supply, PoolSupply{ID: id})
		}
		if id <= 8 {
			load.Samples[id] = sample
		}
	}
	// One large outlier must not set the reference for seven idle accounts.
	outlier := sample
	outlier.FiveUsed = 50000
	load.Samples[8] = outlier
	light := sample
	light.FivePercent, light.FiveUsed = 1, 10
	load.Samples[9] = light
	load.Usage[10] = PoolWindowUsage{Five: 100, Week: 9800}
	m.Supply[10].Ready = at + 1800
	f := &PoolForecast{Tokens: PoolForecastMetric{P50: make([]int64, 24), P90: make([]int64, 24)}}
	report := assessPoolTokens(now, at, m, load, f)
	require.Len(t, report.Inventory, 17)
	require.Equal(t, 15, report.Known)
	require.Equal(t, 15, report.Eligible)
	require.Equal(t, 1, report.Waiting)
	require.EqualValues(t, 1000, report.WaitingTokens)
	require.EqualValues(t, 7*500+5000+990+200+4*1000, report.Remaining)
	require.EqualValues(t, report.Remaining, report.Typical[0].Remaining)
	require.EqualValues(t, report.Remaining+1000, report.Typical[2].Remaining)
	require.Equal(t, "peer", report.Inventory[8].Source)
	require.EqualValues(t, 990, report.Inventory[8].Left)
	require.EqualValues(t, 200, report.Inventory[9].Left)
	require.Equal(t, "offline", report.Inventory[15].State)
	require.EqualValues(t, 1000, report.Inventory[15].Left)
	require.Equal(t, "shared", report.Inventory[16].Source)
	require.Zero(t, report.Inventory[16].Left)
}

func TestPoolMonitorReferencesExpireAndRequireCurrentScope(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	m := PoolMembers{AccountIDs: []int64{1, 2}, Supply: []PoolSupply{{ID: 1}, {ID: 2}}}
	s := PoolTokenSample{Observed: now, FiveReset: now.Add(time.Hour), WeekReset: now.Add(24 * time.Hour), FivePercent: 50, WeekPercent: 50, FiveUsed: 500, WeekUsed: 5000}
	load := PoolLoad{Samples: map[int64]PoolTokenSample{1: s}}
	assess := func(at time.Time) *PoolTokenReport { return assessPoolTokens(at, at.Unix(), m, load, nil) }
	load.Previous = assess(now).Inventory
	load.Samples[1] = PoolTokenSample{}
	h := assess(now.Add(24 * time.Hour))
	require.Equal(t, "history", h.Inventory[0].Source)
	require.Equal(t, "peer", h.Inventory[1].Source)
	require.Zero(t, h.Inventory[1].Calibration)
	load.Previous = h.Inventory
	require.Zero(t, assess(now.Add(29*24*time.Hour)).Known)
	delete(load.Samples, 1)
	require.Zero(t, assess(now).Known)
	load.Usage = map[int64]PoolWindowUsage{1: {Five: 150, Week: 400}}
	h = assess(now)
	require.Equal(t, "load", h.Inventory[1].Source)
	require.EqualValues(t, 150, h.Inventory[1].Left)
	require.Zero(t, h.Inventory[0].Calibration)
}

func TestPoolMonitorWindowFallbackAndExhaustion(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	s := PoolTokenSample{Observed: now.Add(-time.Hour), FiveReset: now.Add(-time.Minute), WeekReset: now.Add(6 * time.Hour), WeekPercent: 100}
	start5, start7, observed := s.WindowStarts(now)
	require.Equal(t, now.Add(-5*time.Hour), start5)
	require.Equal(t, s.WeekReset.Add(-7*24*time.Hour), start7)
	require.Equal(t, s.Observed, observed)
	m := PoolMembers{AccountIDs: []int64{1, 2}, Supply: []PoolSupply{{ID: 1, Ready: now.Unix() + 3600}, {ID: 2}}}
	ref := PoolTokenSample{Observed: now, FiveReset: now.Add(time.Hour), WeekReset: now.Add(24 * time.Hour), FivePercent: 50, WeekPercent: 50, FiveUsed: 500, WeekUsed: 5000}
	load := PoolLoad{Samples: map[int64]PoolTokenSample{1: s, 2: ref}}
	h := assessPoolTokens(now, now.Unix(), m, load, nil)
	require.EqualValues(t, s.WeekReset.Unix(), h.NextRecovery)
	require.Equal(t, "waiting", h.Inventory[0].State)
	require.Zero(t, h.Inventory[0].Left)
	require.EqualValues(t, 500, h.Remaining)
}

func TestPoolMonitorIdlePoolUsesCompletedHistoricalWindows(t *testing.T) {
	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	at := now.Unix()
	load := PoolLoad{Hours: []PoolHistoryHour{
		{At: at - 11*3600, Tokens: 100, ActiveAccounts: 2},
		{At: at - 10*3600, Tokens: 200, ActiveAccounts: 2},
		{At: at - 6*3600, Tokens: 300, ActiveAccounts: 3},
		{At: at, Tokens: 9000, ActiveAccounts: 1},
	}}
	m := PoolMembers{AccountIDs: []int64{1, 2}, Supply: []PoolSupply{{ID: 1}, {ID: 2}}}
	r := assessPoolTokens(now, at, m, load, nil)
	require.Equal(t, "load", r.Inventory[0].Source)
	require.EqualValues(t, 200, r.Inventory[0].Five)
	require.EqualValues(t, 250, r.Inventory[0].Week)
	require.EqualValues(t, 400, r.Remaining)
}
