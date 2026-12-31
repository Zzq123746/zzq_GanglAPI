package service

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
)

// Managed updates are performed by the host service, which owns Docker and the
// release allowlist. The application may only request the latest trusted release.
type ManagedUpdateStatus struct {
	Sync           *ManagedSyncStatus `json:"sync,omitempty"`
	BackupReady    bool               `json:"backup_ready,omitempty"`
	Watchdog       string             `json:"watchdog,omitempty"`
	ResourceAlert  string             `json:"resource_alert,omitempty"`
	State          string             `json:"state"`
	Phase          string             `json:"phase"`
	Message        string             `json:"message"`
	CurrentVersion string             `json:"current_version"`
	LatestVersion  string             `json:"latest_version"`
	HasUpdate      bool               `json:"has_update"`
	ReleaseURL     string             `json:"release_url"`
	UpdatedAt      string             `json:"updated_at"`
	OperationID    string             `json:"operation_id,omitempty"`
}

var ganglRevision = regexp.MustCompile(`^([0-9]+\.[0-9]+\.[0-9]+)-r[1-9][0-9]*$`)

func (s *UpdateService) ManagedUpdatesEnabled() bool { return s.managedDir != "" }

func (s *UpdateService) managedInfo() (*UpdateInfo, error) {
	info := &UpdateInfo{CurrentVersion: s.currentVersion, LatestVersion: s.currentVersion, BuildType: s.buildType, UpdateMode: "container"}
	if !s.ManagedUpdatesEnabled() {
		info.Warning = "请先在 VPS 安装 GanglAPI 更新服务"
		return info, nil
	}
	info.UpdateMode = "managed"
	path := filepath.Join(s.managedDir, "status.json")
	stat, err := os.Stat(path)
	if err != nil || stat.Size() > 64*1024 {
		return nil, infraerrors.New(503, "UPDATER_UNAVAILABLE", "更新服务尚未就绪，请检查 VPS 上的 gangl-updater 服务")
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, infraerrors.New(503, "UPDATER_UNAVAILABLE", "无法读取更新服务状态")
	}
	var status ManagedUpdateStatus
	if err := json.Unmarshal(content, &status); err != nil {
		return nil, infraerrors.New(503, "UPDATER_UNAVAILABLE", "更新服务状态格式错误")
	}
	updated, err := time.Parse(time.RFC3339, status.UpdatedAt)
	if err != nil || time.Since(updated) > 90*time.Second || updated.After(time.Now().Add(time.Minute)) {
		return nil, infraerrors.New(503, "UPDATER_UNAVAILABLE", "更新服务已离线，请检查 VPS 上的 gangl-updater 服务")
	}
	// Older host agents pass the OCI version label and the full release URL.
	// Preserve the application's semantic version for upstream compatibility.
	if m := ganglRevision.FindStringSubmatch(status.CurrentVersion); m != nil && m[1] == s.currentVersion {
		info.CurrentVersion = status.CurrentVersion
	}
	status.CurrentVersion = info.CurrentVersion
	if tag, ok := strings.CutPrefix(status.ReleaseURL, "https://github.com/Zzq123746/zzq_GanglAPI/releases/tag/gangl-v"); ok {
		if m := ganglRevision.FindStringSubmatch(tag); m != nil && m[1] == status.LatestVersion {
			status.LatestVersion = tag
		}
	}
	info.ManagedUpdate = &status
	info.LatestVersion = status.LatestVersion
	if info.LatestVersion == "" {
		info.LatestVersion = s.currentVersion
	}
	info.HasUpdate = status.HasUpdate
	if strings.HasPrefix(status.ReleaseURL, "https://github.com/Zzq123746/zzq_GanglAPI/releases/") {
		info.ReleaseInfo = &ReleaseInfo{Name: "GanglAPI " + info.LatestVersion, HTMLURL: status.ReleaseURL}
	}
	return info, nil
}

func (s *UpdateService) RequestManagedUpdate(ctx context.Context) (*ManagedUpdateStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := s.managedInfo()
	if err != nil {
		return nil, err
	}
	if info.ManagedUpdate == nil {
		return nil, infraerrors.New(409, "UPDATER_NOT_CONFIGURED", "请先安装 GanglAPI 更新服务")
	}
	if info.ManagedUpdate.State == "running" || info.ManagedUpdate.State == "queued" {
		return info.ManagedUpdate, nil
	}
	if !info.HasUpdate {
		return nil, ErrNoUpdateAvailable
	}
	request := struct {
		ID string `json:"id"`
	}{ID: uuid.NewString()}
	content, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(s.managedDir, ".request-*")
	if err != nil {
		return nil, infraerrors.New(503, "UPDATER_REQUEST_FAILED", "无法提交更新请求，请检查更新服务目录权限")
	}
	name := file.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return nil, err
	}
	if err := file.Close(); err != nil {
		return nil, err
	}
	// A hard link publishes an entire request without replacing a queued request.
	if err := os.Link(name, filepath.Join(s.managedDir, "request.json")); err != nil && !os.IsExist(err) {
		return nil, fmt.Errorf("publish update request: %w", err)
	}
	return &ManagedUpdateStatus{State: "queued", Phase: "queued", Message: "更新请求已提交", OperationID: request.ID}, nil
}
