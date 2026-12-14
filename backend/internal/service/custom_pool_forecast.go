package service

import (
	"math"
	"slices"
	"time"
)

const (
	poolDay     = 24
	poolWeek    = 7 * poolDay
	poolRounds  = 28
	poolMaxSpan = 91 * poolDay // 90 local dates, including possible DST changes
)

type PoolForecast struct {
	SampleHours int                `json:"sample_hours"`
	ActiveHours int                `json:"active_hours"`
	Stage       string             `json:"stage"`
	Confidence  string             `json:"confidence"`
	Requests    PoolForecastMetric `json:"requests"`
	Tokens      PoolForecastMetric `json:"tokens"`
}

type PoolForecastMetric struct {
	P50          []int64            `json:"p50"`
	P80          []int64            `json:"p80"`
	P90          []int64            `json:"p90"`
	P95          []int64            `json:"p95"`
	WAPE         *float64           `json:"wape"`
	BaselineWAPE *float64           `json:"baseline_wape"`
	Coverage90   *float64           `json:"coverage90"`
	Tested       int                `json:"tested"`
	Weights      map[string]float64 `json:"weights"`
	Recent       *PoolBacktest      `json:"recent,omitempty"`
	Learned      bool               `json:"learned,omitempty"`
}

// A single, frozen forecast for the last 24 completed hours, reconstructed
// using only data available before its origin.
type PoolBacktest struct {
	P50 [poolDay]int64 `json:"p50"`
	P90 [poolDay]int64 `json:"p90"`
}

func emptyPoolMetric() PoolForecastMetric {
	return PoolForecastMetric{
		P50: []int64{}, P80: []int64{}, P90: []int64{}, P95: []int64{}, Weights: map[string]float64{},
	}
}

// ForecastPoolHours predicts the next 24 whole hours. The open hour is
// deliberately excluded from both the inputs and the prediction targets.
func ForecastPoolHours(hours []PoolHistoryHour, currentHour int64, loc *time.Location) *PoolForecast {
	out := &PoolForecast{Stage: "empty", Confidence: "low", Requests: emptyPoolMetric(), Tokens: emptyPoolMetric()}
	if loc == nil {
		loc = time.UTC
	}
	var requests, tokens [poolMaxSpan]float64
	last := poolMaxSpan
	for _, h := range hours {
		delta := currentHour - h.At
		if delta <= 0 || delta%3600 != 0 || delta > poolMaxSpan*3600 || h.Requests <= 0 || h.Tokens < 0 {
			continue
		}
		age := int(delta / 3600)
		idx := poolMaxSpan - age
		if requests[idx] == 0 {
			out.ActiveHours++
		}
		requests[idx], tokens[idx] = float64(h.Requests), float64(h.Tokens)
		out.SampleHours = max(out.SampleHours, age)
		last = min(last, age)
	}
	n := out.SampleHours
	switch {
	case n == 0:
		return out
	case last > poolWeek:
		out.Stage = "idle"
		return out
	case n < poolDay:
		out.Stage = "live"
	case n < poolWeek:
		out.Stage = "daily"
	case n < 2*poolWeek:
		out.Stage = "weekly"
	default:
		out.Stage = "ensemble"
	}

	// Calendar peers follow local time, while the forecast grid uses elapsed time.
	var slots [poolMaxSpan + poolDay + 1]int
	for i := 0; i <= n+poolDay; i++ {
		t := time.Unix(currentHour+int64(i-n)*3600, 0).In(loc)
		slots[i] = int(t.Weekday())*poolDay + t.Hour()
	}
	out.Requests = fitPoolMetric(requests[poolMaxSpan-n:], slots[:])
	out.Tokens = fitPoolMetric(tokens[poolMaxSpan-n:], slots[:])
	reliable := func(m PoolForecastMetric, maxError, minCoverage float64) bool {
		return m.WAPE != nil && *m.WAPE <= maxError && m.Coverage90 != nil && *m.Coverage90 >= minCoverage
	}
	if n >= poolWeek && out.ActiveHours*4 >= n && last <= poolDay &&
		reliable(out.Requests, 0.4, 0.8) && reliable(out.Tokens, 0.4, 0.8) {
		out.Confidence = "medium"
		if n >= 4*poolWeek && out.ActiveHours*2 >= n &&
			reliable(out.Requests, 0.25, 0.85) && reliable(out.Tokens, 0.25, 0.85) {
			out.Confidence = "high"
		}
	}
	return out
}

type poolModels [7]float64

var poolModelNames = [len(poolModels{})]string{"live", "daily", "baseline", "profile", "adjusted", "weekly", "trend"}

// Sorted signed residuals keep quantile lookup constant-time with a bounded
// calibration window. Negative errors matter when a model overpredicts.
func poolInsert(sorted []float64, x float64) []float64 {
	i, _ := slices.BinarySearch(sorted, x)
	return slices.Insert(sorted, i, x)
}

func poolQuantile(sorted []float64, percentile int) float64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[(len(sorted)*percentile-1)/100]
}

func poolCount(x float64) int64 {
	if x >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(math.Round(math.Max(0, x)))
}

func poolWeights(loss poolModels, n int) poolModels {
	count := 1
	if n >= poolDay {
		count = 3
	}
	if n >= 3*poolDay {
		count = 5
	}
	if n >= poolWeek {
		count = len(loss)
	}
	var weights poolModels
	floor := math.Max(1, slices.Min(loss[:count])*0.1)
	var total float64
	for j := range count {
		scale := loss[j] + floor
		weights[j] = 1 / math.Pow(scale, 4)
		total += weights[j]
	}
	for j := range count {
		weights[j] /= total
	}
	return weights
}

// Compare like hours on workdays and weekends. Adjust the profile only when
// several recent observations agree, so one spike cannot scale an entire day.
func poolProfile(values []float64, slots []int) (profile [poolDay]float64, scale float64) {
	n := len(values)
	var peers [2 * poolDay][]float64
	var storage [2 * poolDay][22]float64
	for j := range peers {
		peers[j] = storage[j][:0]
	}
	group := func(slot int) int {
		if slot < poolDay || slot >= 6*poolDay {
			return poolDay + slot%poolDay
		}
		return slot % poolDay
	}
	for i := max(0, n-21*poolDay); i < n-6; i++ {
		g := group(slots[i])
		peers[g] = poolInsert(peers[g], values[i])
	}
	typical := func(slot int) float64 {
		g := group(slot)
		if len(peers[g]) == 0 {
			g = (g + poolDay) % (2 * poolDay)
		}
		return poolQuantile(peers[g], 50)
	}
	var ratios [6]float64
	recent := ratios[:0]
	for i := n - 6; i < n; i++ {
		if ref := typical(slots[i]); ref > 0 {
			recent = poolInsert(recent, values[i]/ref)
		}
	}
	scale = 1.0
	if len(recent) >= 4 {
		scale = math.Min(2.5, math.Max(0.4, poolQuantile(recent, 50)))
	}
	for i := range profile {
		profile[i] = typical(slots[n+1+i])
	}
	return profile, scale
}

func poolCandidates(values []float64, slots []int) (models [poolDay]poolModels, baseline [poolDay]float64) {
	n := len(values)
	var daily [poolDay]float64
	var counts [poolDay]int
	var weekly [poolWeek][9]float64
	var seen [poolWeek]int
	var ratios [poolDay]float64
	trends := ratios[:0]
	live := values[max(0, n-poolDay)]
	for i := max(0, n-8*poolWeek); i < n; i++ {
		slot, v := slots[i], values[i]
		if seen[slot] < len(weekly[slot]) {
			weekly[slot][seen[slot]] = v
			seen[slot]++
		}
		hour := slot % poolDay
		if i >= n-poolWeek {
			if counts[hour] == 0 {
				daily[hour] = v
			} else {
				daily[hour] += 0.45 * (v - daily[hour])
			}
			counts[hour]++
		}
		if i >= n-poolDay {
			live += 0.25 * (v - live)
			if i >= poolWeek && values[i-poolWeek] > 0 {
				trends = poolInsert(trends, v/values[i-poolWeek])
			}
		}
	}
	trend := 1.0
	if len(trends) >= 6 {
		trend = math.Min(1.8, math.Max(0.6, poolQuantile(trends, 50)))
	}
	var profile [poolDay]float64
	scale := 1.0
	if n >= 3*poolDay {
		profile, scale = poolProfile(values, slots)
	}
	for i := range poolDay {
		slot := slots[n+1+i]
		hour := slot % poolDay
		day := daily[hour]
		if counts[hour] == 0 {
			day = live
		}
		week := day
		peers := weekly[slot][:seen[slot]]
		if len(peers) > 0 {
			slices.Sort(peers)
			week = poolQuantile(peers, 50)
		}
		// Seasonal naive: last week's same hour, then yesterday, then last observation.
		idx := n - 1
		if n >= poolWeek {
			idx = n + 1 + i - poolWeek
		} else if n >= poolDay {
			idx = n - poolDay + (i+1)%poolDay
		}
		baseline[i] = values[idx]
		if n < 3*poolDay {
			profile[i] = day
		}
		models[i] = poolModels{live, day, baseline[i], profile[i], profile[i] * scale, week, week * trend}
	}
	return models, baseline
}

// Fit a nonnegative linear combination of the candidates by normalized
// gradient descent. Train only after the entire validation block has closed.
type poolRegressor struct {
	coef                  poolModels
	baseLoss, learnedLoss float64
	rounds                int
}

func poolEstimate(weights, candidates poolModels) float64 {
	var y float64
	for j, x := range candidates {
		y += weights[j] * x
	}
	return y
}

func (r *poolRegressor) learn(models [poolDay]poolModels, targets []float64, base poolModels) {
	if r.rounds == 0 {
		r.coef = base
	}
	var gradient poolModels
	var energy, baseLoss, learnedLoss float64
	for i, row := range models {
		residual := targets[i] - poolEstimate(r.coef, row)
		baseLoss += math.Abs(targets[i] - poolEstimate(base, row))
		learnedLoss += math.Abs(residual)
		for j, x := range row {
			gradient[j] += residual * x
			energy += x * x
		}
	}
	if energy == 0 {
		return
	}
	r.rounds++
	r.baseLoss = 0.75*r.baseLoss + baseLoss
	r.learnedLoss = 0.75*r.learnedLoss + learnedLoss
	// Bound each step so a single burst cannot replace the entire fit.
	for j, g := range gradient {
		r.coef[j] += math.Max(-0.08, math.Min(0.08, g/energy))
	}
	// Project onto the unit simplex. A previously zero weight must be
	// able to gain mass even if its candidate predicted zero throughout.
	sorted := r.coef
	slices.Sort(sorted[:])
	var sum, threshold float64
	for j := len(sorted) - 1; j >= 0; j-- {
		sum += sorted[j]
		threshold = (sum - 1) / float64(len(sorted)-j)
		if j == 0 || sorted[j-1] <= threshold {
			break
		}
	}
	for j := range r.coef {
		r.coef[j] = math.Min(1, math.Max(0, r.coef[j]-threshold))
	}
}

func fitPoolMetric(values []float64, slots []int) PoolForecastMetric {
	out := emptyPoolMetric()
	out.P50 = make([]int64, poolDay)
	out.P80 = make([]int64, poolDay)
	out.P90 = make([]int64, poolDay)
	out.P95 = make([]int64, poolDay)
	var loss poolModels
	var errors [poolRounds * poolDay]float64
	residuals := errors[:0]
	var hourly [poolDay][]float64
	var storage [poolDay][poolRounds + 2]float64
	for i := range hourly {
		hourly[i] = storage[i][:0]
	}
	var volume, deviation, naiveDeviation float64
	covered := 0
	var regression poolRegressor
	active := 0
	seen := 0
	// With one unobserved hour at the origin, disjoint targets are 25 hours
	// apart. Freeze weights and calibration until all 24 targets have scored.
	rounds := min(poolRounds, (len(values)-1)/(poolDay+1))
	for round := rounds; round >= 0; round-- {
		n := len(values) - round*(poolDay+1)
		weights := poolWeights(loss, n)
		base := weights
		for ; seen < n; seen++ {
			if values[seen] > 0 {
				active++
			}
		}
		learned := n >= 2*poolWeek && regression.rounds >= 4 && regression.learnedLoss < 0.98*regression.baseLoss
		if learned {
			weights = regression.coef
		}
		models, baseline := poolCandidates(values[:n], slots)
		var prediction, scale [poolDay]float64
		var block poolModels
		var mean float64
		if round == 1 {
			out.Recent = &PoolBacktest{}
		}
		for i, candidates := range models {
			prediction[i] = poolEstimate(weights, candidates)
			mean += prediction[i] / poolDay
		}
		for i, candidates := range models {
			// Learn relative errors with a floor for quiet periods. Shrink
			// noisy local quantiles towards the pooled residual distribution.
			scale[i] = math.Max(1, math.Max(prediction[i], 0.2*mean))
			bucket := hourly[slots[n+i+1]%poolDay]
			estimate := func(q int) int64 {
				offset := poolQuantile(residuals, q)
				if len(bucket) >= 6 {
					local := float64(len(bucket)) / float64(len(bucket)+12)
					offset += local * (poolQuantile(bucket, q) - offset)
				}
				return poolCount(prediction[i] + scale[i]*offset)
			}
			if round == 0 {
				out.P50[i] = estimate(50)
				out.P80[i] = estimate(80)
				out.P90[i] = estimate(90)
				out.P95[i] = estimate(95)
				continue
			}
			actual := values[n+i+1]
			p50, p90 := estimate(50), estimate(90)
			if round == 1 {
				out.Recent.P50[i], out.Recent.P90[i] = p50, p90
			}
			volume += actual
			deviation += math.Abs(actual - float64(p50))
			naiveDeviation += math.Abs(actual - baseline[i])
			if actual <= float64(p90) {
				covered++
			}
			for j, candidate := range candidates {
				block[j] += math.Abs(actual - candidate)
			}
		}
		if round == 0 {
			out.Learned = learned
			for j, name := range poolModelNames {
				out.Weights[name] = weights[j]
			}
			break
		}
		if n >= poolWeek && active >= poolWeek/2 {
			regression.learn(models, values[n+1:n+1+poolDay], base)
		}
		for i, pred := range prediction {
			h := slots[n+i+1] % poolDay
			err := (values[n+i+1] - pred) / scale[i]
			residuals = poolInsert(residuals, err)
			hourly[h] = poolInsert(hourly[h], err)
		}
		for j := range loss {
			loss[j] = 0.72*loss[j] + block[j]
		}
	}
	out.Tested = len(residuals)
	if out.Tested > 0 {
		coverage := float64(covered) / float64(out.Tested)
		out.Coverage90 = &coverage
	}
	if volume > 0 {
		wape, baseline := deviation/volume, naiveDeviation/volume
		out.WAPE, out.BaselineWAPE = &wape, &baseline
	}
	return out
}
