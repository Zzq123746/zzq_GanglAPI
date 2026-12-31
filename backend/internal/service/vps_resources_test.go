package service

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/stretchr/testify/require"
)

func TestVPSProtection(t *testing.T) {
	now := time.Now().UTC()
	var m vpsMonitor
	dir := t.TempDir()
	path := filepath.Join(dir, "resources.json")
	check := func(at time.Time, percent int, level string) {
		raw := fmt.Sprintf(`{"schema":1,"checked_at":%q,"protection":%q,"disks":[{"roles":["database"],"total_bytes":100,"usage_percent":%d,"path":"secret"}],"docker":{"key":"secret"}}`, at.Format(time.RFC3339Nano), level, percent)
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		m.refresh(dir, now)
	}
	check(now, 85, "normal")
	require.True(t, m.pauseQuality(qualityArt))
	require.False(t, m.pauseQuality(qualityFP))
	check(now, 90, "paused")
	require.True(t, m.pauseQuality(qualityFP))
	other := t.TempDir()
	require.NoError(t, os.Symlink(path, filepath.Join(other, "resources.json")))
	require.Nil(t, readVPSReport(other))
	check(now.Add(-time.Hour), 20, "normal")
	require.True(t, m.paused())
	require.True(t, m.unavailable.Load())
	for _, bad := range [][]byte{[]byte("{}"), make([]byte, 65537)} {
		require.NoError(t, os.WriteFile(path, bad, 0600))
		m.refresh(dir, now)
		require.True(t, m.paused())
	}
	check(now, 77, "paused")
	require.True(t, m.paused())
	check(now, 74, "normal")
	require.False(t, m.pauseQuality(qualityArt))
	require.False(t, m.unavailable.Load())
	raw, err := json.Marshal(m.latest.Load())
	require.NoError(t, err)
	require.NotContains(t, string(raw), "secret")
}

func TestVPSPreservesAuditAndWarnings(t *testing.T) {
	old := hostResources.latest.Swap(&vpsSnapshot{Protection: "paused"})
	defer hostResources.latest.Store(old)
	sink := &OpsSystemLogSink{}
	sink.persistAccessLogs.Store(true)
	require.False(t, sink.shouldIndex(&logger.LogEvent{Level: "info", Component: "http.access"}))
	require.True(t, sink.shouldIndex(&logger.LogEvent{Level: "warn", Component: "http.access"}))
	require.True(t, sink.shouldIndex(&logger.LogEvent{Level: "info", Component: "audit"}))
}
