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
	require.Equal(t, 3, report.Known)
	require.Equal(t, 4, report.Eligible)
	require.EqualValues(t, 1949900+2700, report.Remaining)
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
