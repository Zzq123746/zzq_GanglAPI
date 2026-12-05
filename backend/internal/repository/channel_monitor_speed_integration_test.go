//go:build integration

package repository

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type speedTestRuntime struct{}

func (speedTestRuntime) GetChannelMonitorRuntime(context.Context) service.ChannelMonitorRuntime {
	return service.ChannelMonitorRuntime{Enabled: true, Mode: service.ChannelMonitorModeV1}
}

func TestChannelMonitorSpeedStorageAndIsolation(t *testing.T) {
	ctx := context.Background()
	repo := NewChannelMonitorRepository(integrationEntClient, integrationDB)
	speed := repo.(service.ChannelMonitorSpeedRepository)
	m := &service.ChannelMonitor{Name: "speed-integration", Provider: "openai", Endpoint: "https://example.test", APIKey: "encrypted",
		PrimaryModel: "test-model", Enabled: true, SpeedTestEnabled: true, IntervalSeconds: 60, SpeedTestIntervalSeconds: 600}
	require.NoError(t, repo.Create(ctx, m))
	t.Cleanup(func() { _ = repo.Delete(ctx, m.ID) })
	m, err := repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.True(t, m.SpeedTestEnabled)
	require.Equal(t, 600, m.SpeedTestIntervalSeconds)
	hash := service.MonitorSpeedConfigHash(m)
	var wg sync.WaitGroup
	var claimed atomic.Int32
	for range 5 {
		wg.Go(func() {
			ok, err := speed.ClaimSpeedTest(ctx, m.ID, m.PrimaryModel, hash)
			if err != nil {
				t.Error(err)
				return
			}
			if ok {
				claimed.Add(1)
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), claimed.Load())
	for _, rate := range []float64{100, 20, 80, 40} {
		require.NoError(t, speed.SaveSpeedSample(ctx, m.ID, m.PrimaryModel, hash, service.MonitorSpeedSample{
			TokensPerSecond: rate, OutputTokens: 80, GenerationMS: 2000, MeasuredAt: time.Now().Add(-time.Minute),
		}))
	}
	rows, err := speed.ListSpeedSamples(ctx, []int64{m.ID})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Samples, 3)
	svc := service.NewChannelMonitorService(repo, nil)
	svc.SetRuntimeReader(speedTestRuntime{})
	views, err := svc.ListUserView(ctx)
	require.NoError(t, err)
	for _, view := range views {
		if view.ID == m.ID {
			require.NotNil(t, view.OutputSpeed)
			require.Equal(t, 40.0, view.OutputSpeed.TokensPerSecond)
			require.Empty(t, view.Timeline, "speed samples must never appear in health history")
			require.Zero(t, view.Availability7d)
		}
	}
	require.NoError(t, repo.MarkChecked(ctx, m.ID, time.Now()))
	m, err = repo.GetByID(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, hash, service.MonitorSpeedConfigHash(m))
	// Every interval is enforced in the database, not just in a process-local timer.
	for _, seconds := range []int{600, 1800, 3600, 10800} {
		m.SpeedTestIntervalSeconds = seconds
		require.NoError(t, repo.Update(ctx, m))
		_, err = integrationDB.ExecContext(ctx, `UPDATE channel_monitor_speed_samples SET last_attempt_at=NOW()-($2 * INTERVAL '1 second') WHERE monitor_id=$1`, m.ID, seconds-10)
		require.NoError(t, err)
		ok, err := speed.ClaimSpeedTest(ctx, m.ID, m.PrimaryModel, hash)
		require.NoError(t, err)
		require.False(t, ok)
		_, err = integrationDB.ExecContext(ctx, `UPDATE channel_monitor_speed_samples SET last_attempt_at=NOW()-($2 * INTERVAL '1 second') WHERE monitor_id=$1`, m.ID, seconds+10)
		require.NoError(t, err)
		ok, err = speed.ClaimSpeedTest(ctx, m.ID, m.PrimaryModel, hash)
		require.NoError(t, err)
		require.True(t, ok)
	}
	// A changed source must not inherit a previous source's speed.
	m.Endpoint = "https://changed.example.test"
	require.NoError(t, repo.Update(ctx, m))
	views, err = svc.ListUserView(ctx)
	require.NoError(t, err)
	for _, view := range views {
		if view.ID == m.ID {
			require.Nil(t, view.OutputSpeed)
		}
	}
	// No new charges after disabling, even when an old record is due.
	m.SpeedTestEnabled = false
	require.NoError(t, repo.Update(ctx, m))
	_, err = integrationDB.ExecContext(ctx, `UPDATE channel_monitor_speed_samples SET last_attempt_at=NOW()-INTERVAL '1 day' WHERE monitor_id=$1`, m.ID)
	require.NoError(t, err)
	ok, err := speed.ClaimSpeedTest(ctx, m.ID, m.PrimaryModel, hash)
	require.NoError(t, err)
	require.False(t, ok)
}
