package service

import (
	"context"
	"errors"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/timezone"
)

type PoolMembers struct {
	Platform    string       `json:"-"`
	Supply      []PoolSupply `json:"-"`
	AccountIDs  []int64      `json:"-"`
	Available   int          `json:"available"`
	Paused503   int          `json:"paused_503"`
	Limited     int          `json:"limited"`
	Failed      int          `json:"failed"`
	Disabled    int          `json:"disabled"`
	Expiring24h int          `json:"expiring_24h"`
}

type PoolPeriod struct {
	Kind         string `json:"kind"`
	Start        string `json:"start"`
	End          string `json:"end"`
	Requests     int64  `json:"requests"`
	Tokens       int64  `json:"tokens"`
	PeakRequests int64  `json:"peak_requests"`
	PeakAt       int64  `json:"peak_at"`
}

type poolMonitorStore interface {
	ScopedPoolHistoryReader
	ScopedPoolToday(context.Context) (*PoolHistory, error)
	ScopedPoolMembers(context.Context) ([]PoolMembers, error)
	ScopedPoolLoad(context.Context, time.Time, []PoolMembers) (map[string]PoolLoad, error)
	LoadPoolCache(context.Context, string) (*PoolHistory, error)
	TouchPoolCache(context.Context, string) error
	SavePoolCache(context.Context, string, *PoolHistory) error
	DuePoolMonitors(context.Context) ([]adminaccess.Principal, error)
}

type poolMonitor struct {
	once sync.Once
	gate chan struct{}
}

// A key is enrolled only after its first authorized history read. No browser
// credentials are retained. A disabled or revoked key stops being scheduled.
func StartPoolMonitor(admin AdminService) func() {
	s, ok := admin.(*adminServiceImpl)
	if !ok || s == nil {
		return func() {}
	}
	reader, ok := s.accountRepo.(poolMonitorStore)
	if !ok {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		for {
			s.poolMonitor.run(ctx, reader)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func (m *poolMonitor) run(ctx context.Context, store poolMonitorStore) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	scan, stop := context.WithTimeout(ctx, 5*time.Second)
	due, err := store.DuePoolMonitors(scan)
	stop()
	if err != nil {
		if ctx.Err() == nil {
			log.Print("[PoolMonitor] schedule lookup failed")
		}
		return
	}
	for i := range due {
		if ctx.Err() != nil {
			return
		}
		p := &due[i]
		if !adminaccess.RouteAllowed(p.Policy, "GET", "/api/v1/admin/accounts/pool-history") {
			continue
		}
		scoped, release := context.WithTimeout(adminaccess.WithPrincipal(ctx, p), 12*time.Second)
		_, err = m.refresh(scoped, store, p.KeyID, true)
		release()
		if err != nil && ctx.Err() == nil {
			log.Print("[PoolMonitor] scheduled refresh failed; retrying next cycle")
		}
	}
}

func matchesPool(h *PoolHistory, members []PoolMembers) bool {
	if h == nil || len(h.Platforms) != len(members) {
		return false
	}
	for i, p := range h.Platforms {
		if p.Platform != members[i].Platform || !slices.Equal(p.AccountIDs, members[i].AccountIDs) {
			return false
		}
	}
	return true
}

// Older cache entries have usage totals but no historical account counts.
// Backfill them once, including on an upgrade during the current day.
func missingPoolActivity(h *PoolHistory) bool {
	for _, p := range h.Platforms {
		for _, hour := range p.Hours {
			if hour.At >= h.CurrentHour-28*86400 && hour.Requests > 0 && hour.ActiveAccounts == 0 {
				return true
			}
		}
	}
	return false
}

func samePoolHealth(h *PoolHistory, members []PoolMembers) bool {
	for i, p := range h.Platforms {
		a, b := p.Health, members[i]
		if a == nil || p.Forecast == nil || a.Available != b.Available || a.Paused503 != b.Paused503 || a.Limited != b.Limited ||
			a.Failed != b.Failed || a.Disabled != b.Disabled || a.Expiring24h != b.Expiring24h {
			return false
		}
	}
	return true
}

// Only today's buckets change between hourly reads. Replace, never append to,
// that day so late log writes and repeated refreshes cannot double-count.
func mergePoolToday(cache, today *PoolHistory, midnight int64) {
	for i := range cache.Platforms {
		p := &cache.Platforms[i]
		update := today.Platforms[i]
		d := len(p.Days)
		if d > 0 && p.Days[d-1].Date == today.Today {
			d--
		}
		p.Days = append(p.Days[:d], update.Days...)
		h := len(p.Hours)
		for h > 0 && p.Hours[h-1].At >= midnight {
			h--
		}
		p.Hours = append(p.Hours[:h], update.Hours...)
	}
	cache.CurrentHour = today.CurrentHour
}

func (m *poolMonitor) refresh(ctx context.Context, store poolMonitorStore, id string, background bool) (*PoolHistory, error) {
	// One aggregation at a time on small hosts. Waiting also counts against the timeout.
	m.once.Do(func() { m.gate = make(chan struct{}, 1) })
	select {
	case m.gate <- struct{}{}:
		defer func() { <-m.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	cached, err := store.LoadPoolCache(ctx, id)
	if err != nil {
		return nil, err
	}
	previous := make(map[string][]PoolTokenAccount)
	if cached != nil {
		for _, p := range cached.Platforms {
			if p.TokenReport != nil {
				previous[p.Platform] = p.TokenReport.Inventory
			}
		}
	}
	members, err := store.ScopedPoolMembers(ctx)
	if err != nil {
		return nil, err
	}
	now := timezone.Now()
	midnight := timezone.StartOfDay(now)
	current := now.Add(-time.Duration(now.Minute()) * time.Minute).Truncate(time.Minute).Unix()
	full := !matchesPool(cached, members) || missingPoolActivity(cached) || cached.Today != now.Format(time.DateOnly) ||
		cached.Timezone != now.Location().String() || cached.CurrentHour > current ||
		(current-midnight.Unix())%3600 != 0
	changed := full || !background || cached.CurrentHour != current || now.Unix()/600 != cached.SampledAt/600
	if !changed && samePoolHealth(cached, members) {
		// Don't rewrite a 90-day JSON document for an unchanged heartbeat.
		return cached, store.TouchPoolCache(ctx, id)
	}
	if full {
		cached, err = store.ScopedPoolHistory(ctx)
	} else if changed {
		var delta *PoolHistory
		delta, err = store.ScopedPoolToday(ctx)
		if err == nil {
			if !matchesPool(delta, members) || delta.Today != cached.Today || delta.CurrentHour != current {
				return nil, errors.New("号池或时间窗口已变化")
			}
			mergePoolToday(cached, delta, midnight.Unix())
		}
	}
	if err != nil {
		return nil, err
	}
	if !matchesPool(cached, members) || cached.CurrentHour != current {
		return nil, errors.New("号池或时间窗口已变化")
	}
	loads, err := store.ScopedPoolLoad(ctx, now, members)
	if err != nil {
		return nil, err
	}
	for i := range cached.Platforms {
		p := &cached.Platforms[i]
		p.Health = &members[i]
		if changed || p.Forecast == nil {
			p.Forecast = ForecastPoolHours(p.Hours, current, now.Location())
			p.Anomaly = poolTrafficSignal(p.Hours, current)
			p.Reports = closedPoolPeriods(p.Hours, midnight)
		}
		p.TokenReport = nil
		if load, ok := loads[p.Platform]; ok {
			load.Previous = previous[p.Platform]
			load.Hours = p.Hours
			p.TokenReport = assessPoolTokens(now, current, members[i], load, p.Forecast)
		}
	}
	cached.SampledAt = now.Unix()
	if err := store.SavePoolCache(ctx, id, cached); err != nil {
		return nil, err
	}
	return cached, nil
}

func closedPoolPeriods(hours []PoolHistoryHour, today time.Time) []PoolPeriod {
	week := today.AddDate(0, 0, -(int(today.Weekday())+6)%7)
	month := today.AddDate(0, 0, 1-today.Day())
	periods := make([]PoolPeriod, 0, 3)
	for _, r := range []struct {
		kind       string
		start, end time.Time
	}{
		{"daily", today.AddDate(0, 0, -1), today},
		{"weekly", week.AddDate(0, 0, -7), week},
		{"monthly", month.AddDate(0, -1, 0), month},
	} {
		report := PoolPeriod{Kind: r.kind, Start: r.start.Format(time.DateOnly), End: r.end.AddDate(0, 0, -1).Format(time.DateOnly)}
		for _, h := range hours {
			if h.At < r.start.Unix() || h.At >= r.end.Unix() {
				continue
			}
			report.Requests += h.Requests
			report.Tokens += h.Tokens
			if h.Requests > report.PeakRequests {
				report.PeakRequests, report.PeakAt = h.Requests, h.At
			}
		}
		periods = append(periods, report)
	}
	return periods
}

// Compare the last complete hour to the same local slot over the prior week.
// Sparse traces do not support a reliable shift alert.
func poolTrafficSignal(hours []PoolHistoryHour, current int64) string {
	var actual int64
	var peers []int64
	for _, h := range hours {
		diff := current - 3600 - h.At
		if diff == 0 {
			actual = h.Requests
		}
		if diff > 0 && diff <= 7*86400 && diff%86400 == 0 && h.Requests > 0 {
			peers = append(peers, h.Requests)
		}
	}
	if len(peers) < 4 {
		return ""
	}
	slices.Sort(peers)
	base := peers[len(peers)/2]
	if base < 10 {
		return ""
	}
	if actual > 2*base {
		return "spike"
	}
	if float64(actual) < 0.35*float64(base) {
		return "drop"
	}
	return ""
}
