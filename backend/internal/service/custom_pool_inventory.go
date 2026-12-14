package service

import (
	"math"
	"slices"
	"time"
)

// Only account-derived observations may become future references. Pool
// medians never feed back into the sample, even after a cache round trip.
type PoolCalibration struct {
	Full int64 `json:"full"`
	At   int64 `json:"at"`
}

type PoolTokenAccount struct {
	ID          int64              `json:"id"`
	State       string             `json:"state"`
	Source      string             `json:"source"`
	Left        int64              `json:"left"`
	Five        int64              `json:"five"`
	Week        int64              `json:"week"`
	Ready       int64              `json:"ready,omitempty"`
	Calibration [2]PoolCalibration `json:"calibration"`
}

var poolDurations = [2]time.Duration{5 * time.Hour, 7 * 24 * time.Hour}

// WindowStarts bounds the batched log scan. For a missing or expired
// reset, use actual traffic in the trailing window instead of zero usage.
func (s PoolTokenSample) WindowStarts(now time.Time) (time.Time, time.Time, time.Time) {
	observed := s.Observed
	if observed.IsZero() || observed.After(now) || now.Sub(observed) > poolDurations[1] {
		observed = now
	}
	starts := [2]time.Time{}
	for i, reset := range [2]time.Time{s.FiveReset, s.WeekReset} {
		starts[i] = now.Add(-poolDurations[i])
		if reset.After(now) && reset.Sub(s.Observed) <= poolDurations[i] && !s.Observed.After(now) && !s.Observed.IsZero() {
			starts[i] = reset.Add(-poolDurations[i])
		}
	}
	return starts[0], starts[1], observed
}

type poolReferences struct {
	now    time.Time
	own    map[int64][2]PoolCalibration
	median [2]float64
	peak   [2]float64
}

func poolEstimates(now time.Time, ids []int64, load PoolLoad) poolReferences {
	e := poolReferences{now: now, own: make(map[int64][2]PoolCalibration)}
	for _, previous := range load.Previous {
		if _, ok := load.Samples[previous.ID]; ok {
			e.own[previous.ID] = previous.Calibration
		}
	}
	var values, small [2][]float64
	for _, id := range ids {
		if load.Shared[id] {
			continue
		}
		s, ok := load.Samples[id]
		prior := e.own[id]
		for i, w := range s.windows(load.Usage[id]) {
			e.peak[i] = math.Max(e.peak[i], float64(w.used)+float64(w.after))
			if !ok {
				continue
			}
			c := prior[i]
			if c.At > now.Unix() || c.At < now.Add(-28*24*time.Hour).Unix() {
				c = PoolCalibration{}
			}
			// Small percentages are noisy. Use them when this is the only
			// reading, but prefer a stable personal or pool reference.
			if w.valid(now, i) && w.used > 0 && w.percent >= 5 && s.Observed.Unix() >= c.At {
				c = PoolCalibration{Full: poolCount(float64(w.used) * 100 / w.percent), At: s.Observed.Unix()}
			}
			prior[i] = c
			if c.Full > 0 {
				values[i] = append(values[i], float64(c.Full))
			} else if w.valid(now, i) && w.used > 0 && w.percent > 0 {
				small[i] = append(small[i], float64(w.used)*100/w.percent)
			}
		}
		e.own[id] = prior
	}
	for i, points := range values {
		if len(points) == 0 {
			points = small[i]
		}
		if n := len(points); n > 0 {
			slices.Sort(points)
			e.median[i] = (points[(n-1)/2] + points[n/2]) / 2
		} else {
			e.peak[i] = math.Max(e.peak[i], historicalPoolLoad(load.Hours, now, poolDurations[i]))
		}
	}
	return e
}

// Last resort when no account can be calibrated. The busiest observed
// window of per-active-account traffic is a load scenario, not a quota.
// The cached history is sorted and sparse. Missing hours consume time.
func historicalPoolLoad(hours []PoolHistoryHour, now time.Time, duration time.Duration) float64 {
	var peak, sum float64
	first := 0
	for i, h := range hours {
		if h.At+3600 > now.Unix() {
			break
		}
		for first < i && hours[first].At <= h.At-int64(duration/time.Second) {
			old := hours[first]
			if old.ActiveAccounts > 0 {
				sum -= float64(old.Tokens) / float64(old.ActiveAccounts)
			}
			first++
		}
		if h.ActiveAccounts > 0 {
			sum += float64(h.Tokens) / float64(h.ActiveAccounts)
		}
		peak = math.Max(peak, sum)
	}
	return peak
}

type poolReading struct {
	observed, reset time.Time
	percent         float64
	used, after     int64
}

func (s PoolTokenSample) windows(u PoolWindowUsage) [2]poolReading {
	if u == (PoolWindowUsage{}) {
		u = PoolWindowUsage{s.FiveUsed, s.WeekUsed, s.After, s.After}
	}
	return [2]poolReading{
		{s.Observed, s.FiveReset, s.FivePercent, u.Five, u.After},
		{s.Observed, s.WeekReset, s.WeekPercent, u.Week, u.WeekAfter},
	}
}

func (w poolReading) valid(now time.Time, i int) bool {
	return !w.observed.IsZero() && !w.observed.After(now) && w.reset.After(now) &&
		w.reset.Sub(w.observed) <= poolDurations[i] && w.percent >= 0 && w.percent <= 100
}

const (
	poolCurrent = iota
	poolHistorical
	poolSimilar
	poolObservedLoad
	poolUncalibrated
)

func (e poolReferences) window(id int64, i int, w poolReading) (tokenWindow, int) {
	valid := w.valid(e.now, i)
	full := float64(e.own[id][i].Full)
	source := poolHistorical
	if full == 0 {
		full, source = e.median[i], poolSimilar
	}
	if full == 0 {
		full, source = e.peak[i], poolObservedLoad
	}
	if valid && w.percent >= 5 && w.used > 0 && e.now.Sub(w.observed) < 15*time.Minute {
		source = poolCurrent
	}
	duration := poolDurations[i]
	// Without a reset timestamp, allow a full window before assuming a refill.
	reset := e.now.Add(duration).Unix()
	spent := float64(w.used)
	if valid {
		reset = w.reset.Unix()
		spent = math.Max(spent, full*w.percent/100)
	}
	if full <= 0 || full >= 1<<53 {
		return tokenWindow{reset: math.MaxInt64}, poolUncalibrated
	}
	return tokenWindow{reset, int64(duration / time.Second), full, math.Max(0, full-spent-float64(w.after))}, source
}

func (e poolReferences) budget(id int64, supply PoolSupply, load PoolLoad) (tokenBudget, PoolTokenAccount) {
	b := tokenBudget{PoolSupply: supply}
	account := PoolTokenAccount{ID: id, Calibration: e.own[id]}
	if load.Shared[id] {
		account.Source = "shared"
		return b, account
	}
	source := poolCurrent
	for i, w := range load.Samples[id].windows(load.Usage[id]) {
		window, kind := e.window(id, i, w)
		source = max(source, kind)
		if i == 0 {
			b.five = window
		} else {
			b.week = window
		}
		if (kind != poolUncalibrated && window.left <= 0) || (w.valid(e.now, i) && w.percent == 100) {
			reset := window.reset
			if kind == poolUncalibrated {
				reset = w.reset.Unix()
			}
			if reset > b.Ready {
				b.Ready = reset
			}
		}
	}
	account.Source = [...]string{"current", "history", "peer", "load", "unknown"}[source]
	account.Five, account.Week = int64(b.five.full), int64(b.week.full)
	account.Left = int64(min(b.five.left, b.week.left))
	return b, account
}
