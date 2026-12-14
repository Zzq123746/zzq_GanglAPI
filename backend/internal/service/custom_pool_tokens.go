package service

import (
	"math"
	"slices"
	"time"
)

// Raw observations stay local. Only per-key capacity estimates survive refresh.
type PoolSupply struct{ ID, Ready, Expires int64 }
type PoolTokenSample struct {
	Observed                  time.Time `json:"codex_usage_updated_at"`
	FiveReset                 time.Time `json:"codex_5h_reset_at"`
	WeekReset                 time.Time `json:"codex_7d_reset_at"`
	FivePercent               float64   `json:"codex_5h_used_percent"`
	WeekPercent               float64   `json:"codex_7d_used_percent"`
	FiveUsed, WeekUsed, After int64     `json:"-"`
}

type PoolWindowUsage struct{ Five, Week, After, WeekAfter int64 }

type PoolLoad struct {
	Usage     map[int64]PoolWindowUsage
	Shared    map[int64]bool
	Previous  []PoolTokenAccount
	Hours     []PoolHistoryHour
	Ten, Hour int64
	Samples   map[int64]PoolTokenSample
}
type PoolTokenReport struct {
	Inventory     []PoolTokenAccount `json:"inventory,omitempty"`
	At            int64              `json:"at"`
	LastTen       int64              `json:"last_ten"`
	LastHour      int64              `json:"last_hour"`
	Eligible      int                `json:"eligible"`
	Known         int                `json:"known"`
	Waiting       int                `json:"waiting"`
	Remaining     int64              `json:"remaining"`
	WaitingTokens int64              `json:"waiting_tokens"`
	Uncertain     int                `json:"uncertain"`
	Recoveries    []int64            `json:"recoveries,omitempty"`
	Delayed       []PoolTokenStep    `json:"delayed,omitempty"`
	NextRecovery  int64              `json:"next_recovery"`
	NextReset     int64              `json:"next_reset"`
	Typical       []PoolTokenStep    `json:"typical,omitempty"`
	High          []PoolTokenStep    `json:"high,omitempty"`
}
type PoolTokenStep struct {
	At        int64 `json:"at"`
	Demand    int64 `json:"demand"`
	Gap       int64 `json:"gap"`
	Remaining int64 `json:"remaining"`
}
type tokenWindow struct {
	reset, duration int64
	full, left      float64
}

type tokenBudget struct {
	PoolSupply
	five, week tokenWindow
}

func (b *tokenBudget) available(at int64) float64 {
	for _, w := range []*tokenWindow{&b.five, &b.week} {
		if at >= w.reset {
			w.reset += (1 + (at-w.reset)/w.duration) * w.duration
			w.left = w.full
		}
	}
	if at < b.Ready || b.Expires != 0 && at >= b.Expires {
		return 0
	}
	return min(b.five.left, b.week.left)
}

func assessPoolTokens(now time.Time, current int64, m PoolMembers, load PoolLoad, f *PoolForecast) *PoolTokenReport {
	out := &PoolTokenReport{At: now.Unix(), LastTen: load.Ten, LastHour: load.Hour}
	var budgets []tokenBudget
	supply := make(map[int64]PoolSupply, len(m.Supply))
	for _, a := range m.Supply {
		if (a.Expires == 0 || a.Expires > now.Unix()) && !load.Shared[a.ID] {
			supply[a.ID] = a
		}
	}
	ids := m.AccountIDs
	if ids == nil {
		for _, a := range m.Supply {
			ids = append(ids, a.ID)
		}
	}
	estimates := poolEstimates(now, ids, load)
	for _, id := range ids {
		a, eligible := supply[id]
		b, account := estimates.budget(id, a, load)
		if !eligible {
			account.State = "offline"
			out.Inventory = append(out.Inventory, account)
			continue
		}
		out.Eligible++
		a = b.PoolSupply
		account.State = "ready"
		if a.Ready > now.Unix() {
			account.State = "waiting"
			account.Ready = a.Ready
		}
		out.Inventory = append(out.Inventory, account)
		if a.Ready > now.Unix() {
			out.Waiting++
			if a.Expires == 0 || a.Expires > a.Ready {
				out.Recoveries = append(out.Recoveries, a.Ready)
			} else {
				out.Uncertain++
			}
		}
		if account.Source == "unknown" {
			continue
		}
		for _, w := range []tokenWindow{b.five, b.week} {
			if w.reset != math.MaxInt64 && (out.NextReset == 0 || w.reset < out.NextReset) {
				out.NextReset = w.reset
			}
		}
		if a.Ready > now.Unix() {
			out.WaitingTokens += account.Left
		} else {
			out.Remaining += int64(b.available(now.Unix()))
		}
		budgets = append(budgets, b)
	}
	slices.Sort(out.Recoveries)
	if len(out.Recoveries) > 0 {
		out.NextRecovery = out.Recoveries[0]
	}
	out.Known = len(budgets)
	if f != nil && out.Known > 0 {
		out.Typical = simulatePoolTokens(now.Unix(), current, budgets, load, f.Tokens.P50)
		out.High = simulatePoolTokens(now.Unix(), current, budgets, load, f.Tokens.P90)
		if out.Waiting > 0 {
			for i := range budgets {
				if budgets[i].Ready > now.Unix() {
					budgets[i].Ready += 1800
				}
			}
			out.Delayed = simulatePoolTokens(now.Unix(), current, budgets, load, f.Tokens.P50)
		}
	}
	return out
}

// Charge each request's token equivalent to both windows on the same account.
// Split at hour boundaries and reassess availability at most ten minutes apart.
func simulatePoolTokens(at, current int64, initial []tokenBudget, load PoolLoad, hourly []int64) []PoolTokenStep {
	if len(hourly) != 24 {
		return nil
	}
	budgets := append([]tokenBudget(nil), initial...)
	steps := make([]PoolTokenStep, 0, 150)
	rate := .5*float64(load.Hour) + 3*float64(load.Ten)
	for at < current+25*3600 {
		index := (at - current) / 3600
		end := min(at+600, current+(index+1)*3600)
		if index > 0 {
			rate = float64(hourly[index-1])
		}
		// Split each ten-minute interval at actual recovery, expiry and reset
		// instants. End-of-interval supply cannot cover an earlier gap.
		var demand, gap, remaining float64
		boundaries := []int64{end}
		for i := range budgets {
			b := &budgets[i]
			for _, t := range []int64{b.Ready, b.Expires, b.five.reset, b.week.reset} {
				if t > at && t < end {
					boundaries = append(boundaries, t)
				}
			}
		}
		slices.Sort(boundaries)
		begin := at
		for _, stop := range slices.Compact(boundaries) {
			need := rate * float64(stop-begin) / 3600
			demand += need
			var supply float64
			for i := range budgets {
				supply += budgets[i].available(begin)
			}
			if supply > 0 {
				fraction := min(1, need/supply)
				for i := range budgets {
					b := &budgets[i]
					spend := b.available(begin) * fraction
					b.five.left -= spend
					b.week.left -= spend
				}
			}
			gap += math.Max(0, need-supply)
			begin = stop
		}
		for i := range budgets {
			remaining += budgets[i].available(end)
		}
		steps = append(steps, PoolTokenStep{At: at, Demand: int64(math.Round(demand)), Gap: int64(math.Round(gap)), Remaining: int64(math.Round(remaining))})
		at = end
	}
	return steps
}
