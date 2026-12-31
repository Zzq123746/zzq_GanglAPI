package service

import (
	"encoding/json"
	"io"
	"os"
	"sync/atomic"
	"time"
)

// The container only reads a small, path-free report. Docker and backup
// privileges stay on the host. Ignore unrecognized fields from newer agents.
type vpsSnapshot struct {
	Schema     int       `json:"schema"`
	CheckedAt  time.Time `json:"checked_at"`
	Level      string    `json:"alert_level"`
	Summary    string    `json:"summary"`
	Protection string    `json:"protection"`
	Disks      []struct {
		Roles   []string `json:"roles"`
		Free    uint64   `json:"free_bytes"`
		Total   uint64   `json:"total_bytes"`
		Percent float64  `json:"usage_percent"`
	} `json:"disks"`
	Sizes struct {
		Database    *uint64 `json:"database"`
		WAL         *uint64 `json:"wal"`
		Redis       *uint64 `json:"redis"`
		Application *uint64 `json:"application"`
		Backups     *uint64 `json:"backups"`
		Logs        *uint64 `json:"logs"`
	} `json:"sizes"`
	Images   string `json:"images"`
	Postgres *bool  `json:"postgres_running"`
	Memory   struct {
		Available uint64 `json:"available_bytes"`
		Total     uint64 `json:"total_bytes"`
		SwapTotal uint64 `json:"swap_total_bytes"`
		SwapUsed  uint64 `json:"swap_used_bytes"`
		Level     string `json:"alert_level"`
	} `json:"memory"`
	Retention int `json:"image_retention_days"`
	Cleanup   struct {
		Skipped     bool   `json:"skipped"`
		Reason      string `json:"reason"`
		ImageError  bool   `json:"image_error"`
		BackupError bool   `json:"backup_error"`
		Protected   int    `json:"protected"`
		Images      int    `json:"images"`
		Backups     int    `json:"backups"`
		Limit       int    `json:"backup_limit"`
	} `json:"cleanup"`
	LastCleanup *struct {
		At      time.Time `json:"at"`
		Images  int       `json:"images"`
		Backups int       `json:"backups"`
	} `json:"last_cleanup"`
}

type vpsMonitor struct {
	latest      atomic.Pointer[vpsSnapshot]
	unavailable atomic.Bool
}

var hostResources vpsMonitor

func (m *vpsMonitor) refresh(dir string, now time.Time) {
	if dir == "" {
		return
	}
	report := readVPSReport(dir)
	if report == nil || report.CheckedAt.After(now.Add(time.Minute)) {
		m.unavailable.Store(true)
		return
	}
	// A broken, stale or out-of-order snapshot must not undo disk protection.
	if prev := m.latest.Load(); prev != nil && (report.CheckedAt.Before(prev.CheckedAt) || now.Sub(report.CheckedAt) > 15*time.Minute) {
		m.unavailable.Store(true)
		return
	}
	m.latest.Store(report)
	m.unavailable.Store(false)
}

func readVPSReport(dir string) *vpsSnapshot {
	const limit = 64 << 10
	const file = "resources.json"
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer func() { _ = root.Close() }()
	stat, err := root.Lstat(file)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > limit {
		return nil
	}
	f, err := root.Open(file)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	if opened, err := f.Stat(); err != nil || !os.SameFile(stat, opened) {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	var r vpsSnapshot
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &r) != nil || r.Schema != 1 || r.CheckedAt.IsZero() || len(r.Disks) == 0 {
		return nil
	}
	switch r.Protection {
	case "normal", "pelican", "paused":
	default:
		return nil
	}
	for _, disk := range r.Disks {
		if disk.Total == 0 || disk.Free > disk.Total || disk.Percent < 0 || disk.Percent > 100 || len(disk.Roles) == 0 {
			return nil
		}
		if disk.Percent >= 90 {
			r.Protection = "paused"
		} else if disk.Percent >= 85 && r.Protection == "normal" {
			r.Protection = "pelican"
		}
	}
	return &r
}

func (m *vpsMonitor) paused() bool {
	report := m.latest.Load()
	return report != nil && report.Protection == "paused"
}

func (m *vpsMonitor) pauseQuality(lane string) bool {
	r := m.latest.Load()
	return r != nil && (r.Protection == "paused" || (r.Protection == "pelican" && lane == qualityArt))
}

// Cleanup checks are per process, so a restart never displays a made-up success.
type retentionCheck struct {
	At     time.Time `json:"at"`
	Days   int       `json:"days"`
	Failed bool      `json:"failed"`
}
type retentionTracker struct {
	quality, requests, audit atomic.Pointer[retentionCheck]
}

var retentionChecks retentionTracker

func retentionResult(days int, err error) *retentionCheck {
	return &retentionCheck{At: time.Now(), Days: days, Failed: err != nil}
}

type VPSResources struct {
	Report   *vpsSnapshot    `json:"report"`
	Stale    bool            `json:"stale"`
	Quality  *retentionCheck `json:"quality"`
	Requests *retentionCheck `json:"requests"`
	Audit    *retentionCheck `json:"audit"`
}

func CurrentVPSResources() VPSResources {
	r := hostResources.latest.Load()
	return VPSResources{Report: r, Stale: hostResources.unavailable.Load() || r == nil || time.Since(r.CheckedAt) > 15*time.Minute,
		Quality: retentionChecks.quality.Load(), Requests: retentionChecks.requests.Load(), Audit: retentionChecks.audit.Load()}
}
