package service

import (
	"context"
	"sync"
	"time"
)

// Read-only telemetry. Only the host updater can declare an image installable.
type ManagedSyncStatus struct {
	OfficialVersion string `json:"official_version,omitempty"`
	Phase           string `json:"phase"`
	CheckedAt       string `json:"checked_at,omitempty"`
	CloudAt         string `json:"cloud_at,omitempty"`
	RunID           int64  `json:"run_id,omitempty"`
}

type managedSyncReader interface {
	FetchManagedSync(context.Context, string) (ManagedSyncStatus, error)
	ManagedSyncInterval() time.Duration
}

type managedSyncCache struct {
	mu        sync.Mutex
	snapshot  ManagedSyncStatus
	refreshAt time.Time
	version   string
	fetching  bool
}

// Never hold up host health checks during a GitHub outage. The open panel
// polls locally every two seconds, sharing one bounded refresh across admins.
func (s *UpdateService) managedSync(published string) *ManagedSyncStatus {
	reader, ok := s.githubClient.(managedSyncReader)
	if !ok {
		return nil
	}
	cache := &s.cloud
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if !cache.fetching && (cache.version != published || time.Now().After(cache.refreshAt)) {
		cache.fetching = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			data, err := reader.FetchManagedSync(ctx, published)
			cache.mu.Lock()
			defer cache.mu.Unlock()
			if err != nil {
				if data.OfficialVersion == "" {
					data = cache.snapshot
				}
				data.Phase = "unavailable"
			} else {
				data.CheckedAt = time.Now().UTC().Format(time.RFC3339)
			}
			cache.snapshot = data
			cache.version = published
			cache.refreshAt = time.Now().Add(reader.ManagedSyncInterval())
			cache.fetching = false
		}()
	}
	if cache.version != published {
		return &ManagedSyncStatus{Phase: "checking"}
	}
	snapshot := cache.snapshot
	return &snapshot
}
