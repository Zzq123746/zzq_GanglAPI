package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type homepageMonitorSettings struct {
	service.SettingRepository
	values map[string]string
}

func (s homepageMonitorSettings) GetMultiple(context.Context, []string) (map[string]string, error) {
	return s.values, nil
}

func TestPublicHomepageMonitoringRespectsDisabledAndV2Modes(t *testing.T) {
	for _, values := range []map[string]string{
		{service.SettingKeyChannelMonitorEnabled: "false", service.SettingKeyChannelMonitorMode: "v1"},
		{service.SettingKeyChannelMonitorEnabled: "true", service.SettingKeyChannelMonitorMode: "v2"},
	} {
		reader := &monitorUserReaderStub{}
		h := &ChannelMonitorUserHandler{monitorService: reader, settingService: service.NewSettingService(homepageMonitorSettings{values: values}, &config.Config{})}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/home/model-monitoring", nil)
		h.PublicHomepage(c)
		require.Equal(t, http.StatusOK, w.Code)
		require.Contains(t, w.Body.String(), `"items":[]`)
		require.Zero(t, reader.calls)
	}
}

func TestPublicHomepageMonitoringIsOptInAndSeparateFromConsoleAccess(t *testing.T) {
	reader := &monitorUserReaderStub{rows: []*service.UserMonitorView{
		{ID: 99, Name: "private monitor", GroupName: "secret-group", Provider: "openai", PrimaryModel: "private-model"},
		{ID: 100, Name: "internal name", GroupName: "source-A", Provider: "openai", PrimaryModel: "gpt-6-astra", PublicOnHomepage: true,
			SpeedTestEnabled: true, OutputSpeed: &service.MonitorOutputSpeed{TokensPerSecond: 40, SampleCount: 3, MeasuredAt: time.Now(), ExpiresAt: time.Now().Add(time.Hour)},
			LatestQuota: &domain.MonitorQuotaSnapshot{Source: "secret-balance"}, Availability7d: 97,
			Timeline: []service.UserMonitorTimelinePoint{{CheckedAt: time.Now(), Status: "operational"}}},
	}, detail: &service.UserMonitorDetail{ID: 100, Name: "internal name", GroupName: "source-A", Provider: "openai", PublicOnHomepage: true}}
	permissions := &channelMonitorV2GroupAuthorizerStub{groups: []service.Group{{ID: 50, Name: "subscription-B", Platform: "openai"}}}
	h := &ChannelMonitorUserHandler{monitorService: reader, groupAuthorizer: permissions}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/home/model-monitoring", nil)
	h.PublicHomepage(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Empty(t, permissions.calls, "public endpoint must not require a user identity")
	var body struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 1)
	require.Equal(t, "gpt-6-astra", body.Data.Items[0]["primary_model"])
	require.Equal(t, true, body.Data.Items[0]["speed_test_enabled"])
	require.Contains(t, w.Body.String(), `"tokens_per_second":40`)
	for _, key := range []string{"id", "name", "group_name", "visible_group_ids", "endpoint", "api_key", "latest_quota"} {
		require.NotContains(t, body.Data.Items[0], key)
	}
	require.NotContains(t, w.Body.String(), "secret")
	require.NotContains(t, w.Body.String(), "internal name")
	// Publishing on the homepage must never grant access to another group's console detail.
	w = monitorRequest(h, "/channel-monitors/100/status", service.RoleUser, 8)
	require.Equal(t, http.StatusNotFound, w.Code)
	w = monitorRequest(h, "/channel-monitors", service.RoleUser, 8)
	require.Contains(t, w.Body.String(), `"items":[]`)
}

func TestPublicHomepageMonitoringChoosesNewestPublicResult(t *testing.T) {
	now := time.Now()
	reader := &monitorUserReaderStub{rows: []*service.UserMonitorView{
		{Provider: "openai", PrimaryModel: "gpt-6-astra", PublicOnHomepage: true, Availability7d: 80, Timeline: []service.UserMonitorTimelinePoint{{CheckedAt: now.Add(-time.Hour)}}},
		{Provider: "openai", PrimaryModel: "gpt-6-astra", PublicOnHomepage: true, Availability7d: 99, Timeline: []service.UserMonitorTimelinePoint{{CheckedAt: now}}},
	}}
	h := &ChannelMonitorUserHandler{monitorService: reader}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/home/model-monitoring", nil)
	h.PublicHomepage(c)
	var body struct {
		Data struct {
			Items []publicHomeMonitor `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 1)
	require.Equal(t, 99.0, body.Data.Items[0].Availability7d)
}
