package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type managedReaderStub struct {
	GitHubReleaseClient
	calls atomic.Int32
}

func (*managedReaderStub) ManagedSyncInterval() time.Duration { return time.Hour }
func (r *managedReaderStub) FetchManagedSync(context.Context, string) (ManagedSyncStatus, error) {
	r.calls.Add(1)
	return ManagedSyncStatus{}, errors.New("unreachable")
}

func TestManagedCloudFailureDoesNotBlockUpdates(t *testing.T) {
	svc := managedTestService(t)
	reader := &managedReaderStub{}
	svc.githubClient = reader
	writeManagedStatus(t, svc, ManagedUpdateStatus{
		State: "idle", CurrentVersion: "0.2.26-r74", LatestVersion: "0.2.26", HasUpdate: true,
		ReleaseURL: "https://github.com/Zzq123746/zzq_GanglAPI/releases/tag/gangl-v0.2.26-r75",
		UpdatedAt:  time.Now().UTC().Format(time.RFC3339),
	})
	require.Eventually(t, func() bool {
		info, err := svc.CheckUpdate(context.Background(), true)
		return err == nil && info.ManagedUpdate.Sync.Phase == "unavailable"
	}, time.Second, time.Millisecond)
	info, err := svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.Equal(t, "0.2.26-r74", info.CurrentVersion)
	require.Equal(t, "0.2.26-r75", info.LatestVersion)
	require.True(t, info.HasUpdate)
	require.EqualValues(t, 1, reader.calls.Load())
	_, err = svc.RequestManagedUpdate(context.Background())
	require.NoError(t, err)
}
