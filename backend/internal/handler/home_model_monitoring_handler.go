package handler

import (
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// A dedicated public DTO excludes internal monitor IDs/names, groups, endpoints,
// credentials and account quota snapshots even when quota display is enabled.
type publicHomeMonitor struct {
	SpeedTestEnabled bool                              `json:"speed_test_enabled,omitempty"`
	OutputSpeed      *service.MonitorOutputSpeed       `json:"output_speed,omitempty"`
	Provider         string                            `json:"provider"`
	PrimaryModel     string                            `json:"primary_model"`
	ModelCreated     int64                             `json:"model_created,omitempty"`
	PrimaryStatus    string                            `json:"primary_status"`
	PrimaryLatencyMs *int                              `json:"primary_latency_ms"`
	Availability7d   float64                           `json:"availability_7d"`
	Timeline         []channelMonitorUserTimelinePoint `json:"timeline"`
}

func (h *ChannelMonitorUserHandler) PublicHomepage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	items := make([]publicHomeMonitor, 0)
	if !h.featureEnabled(c) {
		response.Success(c, gin.H{"items": items})
		return
	}
	views, err := h.monitorService.ListUserView(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	// Pick one explicitly public source per model, using its newest sample.
	indexes := make(map[string]int)
	checked := make(map[string]time.Time)
	for _, view := range views {
		if view == nil || !view.PublicOnHomepage || view.PrimaryModel == "quota" {
			continue
		}
		key := view.Provider + ":" + strings.ToLower(strings.TrimSpace(view.PrimaryModel))
		last := time.Time{}
		for _, point := range view.Timeline {
			if point.CheckedAt.After(last) {
				last = point.CheckedAt
			}
		}
		index, exists := indexes[key]
		if exists && !last.After(checked[key]) {
			continue
		}
		item := publicHomeMonitorFromView(view)
		if exists {
			items[index] = item
		} else {
			indexes[key] = len(items)
			items = append(items, item)
		}
		checked[key] = last
	}
	response.Success(c, gin.H{"items": items})
}

func publicHomeMonitorFromView(view *service.UserMonitorView) publicHomeMonitor {
	timeline := make([]channelMonitorUserTimelinePoint, 0, len(view.Timeline))
	for _, point := range view.Timeline {
		timeline = append(timeline, channelMonitorUserTimelinePoint{Status: point.Status, LatencyMs: point.LatencyMs, CheckedAt: point.CheckedAt.UTC().Format(time.RFC3339)})
	}
	return publicHomeMonitor{SpeedTestEnabled: view.SpeedTestEnabled, OutputSpeed: view.OutputSpeed, Provider: view.Provider, PrimaryModel: view.PrimaryModel, PrimaryStatus: view.PrimaryStatus,
		ModelCreated: homeModelCreated(view.PrimaryModel), PrimaryLatencyMs: view.PrimaryLatencyMs, Availability7d: view.Availability7d, Timeline: timeline}
}
