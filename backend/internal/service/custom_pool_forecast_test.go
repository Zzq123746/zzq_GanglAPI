//go:build unit

package service

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const poolTestNow = int64(1_800_000_000)

func poolExample(age, requests int64) PoolHistoryHour {
	return PoolHistoryHour{At: poolTestNow - age*3600, Requests: requests, Tokens: requests * 100}
}

func TestForecastPoolHoursColdStart(t *testing.T) {
	incomplete := []PoolHistoryHour{poolExample(0, 9000), poolExample(-1, 7000)}
	empty := ForecastPoolHours(incomplete, poolTestNow, nil)
	require.Equal(t, "empty", empty.Stage)
	require.NotNil(t, empty.Tokens.P95)
	require.Empty(t, empty.Tokens.P95)

	got := ForecastPoolHours([]PoolHistoryHour{poolExample(1, 5)}, poolTestNow, time.UTC)
	require.Equal(t, "live", got.Stage)
	require.Equal(t, 1, got.SampleHours)
	require.Equal(t, 1, got.ActiveHours)
	require.Equal(t, "low", got.Confidence)
	require.Len(t, got.Requests.P50, 24)
	require.EqualValues(t, 5, got.Requests.P50[0])
	require.EqualValues(t, 500, got.Tokens.P95[23])
	require.Nil(t, got.Requests.WAPE)
	require.Nil(t, got.Requests.BaselineWAPE)
	require.Nil(t, got.Requests.Coverage90)
	require.Equal(t, got, ForecastPoolHours(append(incomplete, poolExample(1, 5)), poolTestNow, time.UTC))
}

func TestForecastPoolHoursSparseAndIdle(t *testing.T) {
	idle := ForecastPoolHours([]PoolHistoryHour{poolExample(169, 9)}, poolTestNow, time.UTC)
	require.Equal(t, "idle", idle.Stage)
	require.Empty(t, idle.Requests.P50)
	for n, stage := range map[int64]string{24: "daily", 168: "weekly", 336: "ensemble"} {
		got := ForecastPoolHours([]PoolHistoryHour{poolExample(n, 9), poolExample(2, 1)}, poolTestNow, time.UTC)
		require.Equal(t, stage, got.Stage)
		require.EqualValues(t, n, got.SampleHours)
		require.Equal(t, 2, got.ActiveHours)
		require.Equal(t, "low", got.Confidence)
		require.Len(t, got.Requests.P50, 24)
	}
}

func TestForecastPoolHoursWalkForwardNoLookahead(t *testing.T) {
	// At the sole test origin, only the oldest observation is available.
	// The next hour remains open; all 24 validation targets have value 8.
	hours := []PoolHistoryHour{poolExample(26, 2), poolExample(25, 99999)}
	for i := int64(1); i <= poolDay; i++ {
		hours = append(hours, poolExample(i, 8))
	}
	plan := ForecastPoolHours(hours, poolTestNow, time.UTC)
	for _, metric := range []PoolForecastMetric{plan.Requests, plan.Tokens} {
		require.Equal(t, 24, metric.Tested)
		require.NotNil(t, metric.WAPE)
		require.NotNil(t, metric.BaselineWAPE)
		require.NotNil(t, metric.Coverage90)
		require.Equal(t, 0.75, *metric.WAPE)
		require.Equal(t, 0.75, *metric.BaselineWAPE)
		require.Zero(t, *metric.Coverage90)
	}
}

func poolTestTraffic() []PoolHistoryHour {
	hours := make([]PoolHistoryHour, 90*poolDay)
	for i := range hours {
		age := int64(i + 1)
		v := int64(30 + i%7)
		if age%poolDay == 23 {
			v += 240
		}
		hours[i] = poolExample(age, v)
	}
	return hours
}

func TestForecastPoolHoursPeaksAndQuantiles(t *testing.T) {
	got := ForecastPoolHours(poolTestTraffic(), poolTestNow, time.UTC)
	require.Equal(t, "ensemble", got.Stage)
	for _, metric := range []PoolForecastMetric{got.Requests, got.Tokens} {
		require.Greater(t, metric.P50[0], 3*metric.P50[1])
		require.Equal(t, poolRounds*poolDay, metric.Tested)
		require.NotNil(t, metric.Coverage90)
		require.GreaterOrEqual(t, *metric.Coverage90, 0.0)
		require.LessOrEqual(t, *metric.Coverage90, 1.0)
		var total float64
		for _, w := range metric.Weights {
			total += w
		}
		require.InDelta(t, 1.0, total, 1e-9)
		for i := range poolDay {
			require.GreaterOrEqual(t, metric.P50[i], int64(0))
			require.LessOrEqual(t, metric.P50[i], metric.P80[i])
			require.LessOrEqual(t, metric.P80[i], metric.P90[i])
			require.LessOrEqual(t, metric.P90[i], metric.P95[i])
		}
	}
}

func TestForecastPoolRecentBacktestBlindToTargets(t *testing.T) {
	hours := poolTestTraffic()
	before := ForecastPoolHours(hours, poolTestNow, time.UTC)
	require.NotNil(t, before.Requests.Recent)
	for i := range poolDay + 1 {
		hours[i].Requests *= 20
		hours[i].Tokens *= 10
	}
	after := ForecastPoolHours(hours, poolTestNow, time.UTC)
	require.Equal(t, before.Requests.Recent, after.Requests.Recent)
	require.Equal(t, before.Tokens.Recent, after.Tokens.Recent)
	require.NotEqual(t, before.Requests.P50, after.Requests.P50)
	require.Equal(t, "low", after.Confidence)
}

func TestForecastPoolProfileAndRegression(t *testing.T) {
	var slots [4*poolWeek + poolDay + 1]int
	values := make([]float64, 4*poolWeek)
	for i := range slots {
		slots[i] = i % poolWeek
		if i < len(values) {
			values[i] = 100
			if i%poolWeek < poolDay || i%poolWeek >= 6*poolDay {
				values[i] = 25
			}
		}
	}
	values[len(values)-1] = 5000
	profile, scale := poolProfile(values, slots[:])
	require.Equal(t, 1.0, scale)
	require.Equal(t, 25.0, profile[0])
	require.Equal(t, 100.0, profile[23])
	var models [poolDay]poolModels
	for i := range models {
		models[i] = poolModels{100, 0}
	}
	var regression poolRegressor
	for range 8 {
		regression.learn(models, values[:poolDay], poolModels{0.8, 0.2})
	}
	require.Less(t, regression.learnedLoss, regression.baseLoss)
	require.Less(t, regression.coef[0], 0.5)
	var total float64
	for _, weight := range regression.coef {
		require.GreaterOrEqual(t, weight, 0.0)
		total += weight
	}
	require.InDelta(t, 1, total, 1e-9)
}

func BenchmarkForecastPoolHours(b *testing.B) {
	hours := poolTestTraffic()
	b.ReportAllocs()
	for b.Loop() {
		ForecastPoolHours(hours, poolTestNow, time.UTC)
	}
}
