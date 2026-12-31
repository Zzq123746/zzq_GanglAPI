package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func managedTestService(t *testing.T) *UpdateService {
	t.Helper()
	svc := NewUpdateService(nil, nil, "0.2.26", "container")
	svc.managedDir = t.TempDir()
	return svc
}

func writeManagedStatus(t *testing.T, svc *UpdateService, status ManagedUpdateStatus) {
	t.Helper()
	content, err := json.Marshal(status)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(svc.managedDir, "status.json"), content, 0644))
}

func TestManagedUpdateUsesHostReleaseAndQueuesOnce(t *testing.T) {
	svc := managedTestService(t)
	writeManagedStatus(t, svc, ManagedUpdateStatus{
		State: "idle", LatestVersion: "0.2.27", HasUpdate: true, UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		ResourceAlert: "VPS 预警 · 数据库分区已用 85%",
	})
	info, err := svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.True(t, info.HasUpdate)
	require.Equal(t, "managed", info.UpdateMode)
	require.Equal(t, "VPS 预警 · 数据库分区已用 85%", info.ManagedUpdate.ResourceAlert)
	status, err := svc.RequestManagedUpdate(context.Background())
	require.NoError(t, err)
	require.Equal(t, "queued", status.State)
	first, err := os.ReadFile(filepath.Join(svc.managedDir, "request.json"))
	require.NoError(t, err)
	_, err = svc.RequestManagedUpdate(context.Background())
	require.NoError(t, err)
	second, err := os.ReadFile(filepath.Join(svc.managedDir, "request.json"))
	require.NoError(t, err)
	require.Equal(t, first, second)
	require.ErrorContains(t, svc.PerformUpdate(context.Background()), "Docker")
	require.ErrorContains(t, svc.Rollback(), "容器")
}

func TestManagedUpdateRejectsStaleMissingAndOversizedStatus(t *testing.T) {
	svc := managedTestService(t)
	_, err := svc.RequestManagedUpdate(context.Background())
	require.Error(t, err)
	writeManagedStatus(t, svc, ManagedUpdateStatus{State: "idle", HasUpdate: true, UpdatedAt: time.Now().Add(-3 * time.Minute).Format(time.RFC3339)})
	_, err = svc.RequestManagedUpdate(context.Background())
	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(svc.managedDir, "request.json"))
	require.NoError(t, os.WriteFile(filepath.Join(svc.managedDir, "status.json"), []byte(strings.Repeat(" ", 70*1024)), 0644))
	_, err = svc.CheckUpdate(context.Background(), false)
	require.Error(t, err)
}

func TestManagedUpdateBusyAndNoUpdateDoNotQueue(t *testing.T) {
	svc := managedTestService(t)
	writeManagedStatus(t, svc, ManagedUpdateStatus{State: "running", UpdatedAt: time.Now().Format(time.RFC3339)})
	status, err := svc.RequestManagedUpdate(context.Background())
	require.NoError(t, err)
	require.Equal(t, "running", status.State)
	require.NoFileExists(t, filepath.Join(svc.managedDir, "request.json"))
	writeManagedStatus(t, svc, ManagedUpdateStatus{State: "idle", UpdatedAt: time.Now().Format(time.RFC3339)})
	_, err = svc.RequestManagedUpdate(context.Background())
	require.ErrorIs(t, err, ErrNoUpdateAvailable)
}

func TestContainerUpdateCannotInstallOfficialBinary(t *testing.T) {
	svc := NewUpdateService(nil, nil, "0.2.26", "container")
	svc.containerMode = true
	info, err := svc.CheckUpdate(context.Background(), true)
	require.NoError(t, err)
	require.Equal(t, "container", info.UpdateMode)
	require.False(t, info.HasUpdate)
	require.Error(t, svc.PerformUpdate(context.Background()))
	require.Error(t, svc.RollbackToVersion(context.Background(), "0.2.23"))
}
