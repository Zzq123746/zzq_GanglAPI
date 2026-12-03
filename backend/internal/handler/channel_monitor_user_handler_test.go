package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type monitorUserReaderStub struct {
	rows   []*service.UserMonitorView
	detail *service.UserMonitorDetail
	calls  int
}

func (s *monitorUserReaderStub) ListUserView(context.Context) ([]*service.UserMonitorView, error) {
	s.calls++
	return s.rows, nil
}
func (s *monitorUserReaderStub) GetUserDetail(context.Context, int64) (*service.UserMonitorDetail, error) {
	s.calls++
	return s.detail, nil
}

func monitorRequest(h *ChannelMonitorUserHandler, path, role string, userID int64) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if userID > 0 {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: userID})
		}
		c.Set(string(middleware.ContextKeyUserRole), role)
	})
	router.GET("/channel-monitors", h.List)
	router.GET("/channel-monitors/:id/status", h.GetStatus)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestChannelMonitorUserListScopesToSubscriptionsAndAdminSeesAll(t *testing.T) {
	reader := &monitorUserReaderStub{rows: []*service.UserMonitorView{
		{ID: 1, Name: "paid monitor", GroupName: "paid", Provider: "openai"},
		{ID: 2, Name: "private monitor", GroupName: "free_trial", Provider: "openai"},
		{ID: 3, Name: "unassigned", GroupName: "", Provider: "openai"},
		{ID: 4, Name: "other platform", GroupName: "paid", Provider: "anthropic"},
		{ID: 5, Name: "mixed monitor", GroupName: "mixed", Provider: "gemini"},
	}}
	permissions := &channelMonitorV2GroupAuthorizerStub{groups: []service.Group{
		{ID: 10, Name: " paid ", Platform: "OpenAI"},
		{ID: 11, Name: "mixed", Platform: service.PlatformComposite},
	}}
	h := &ChannelMonitorUserHandler{monitorService: reader, groupAuthorizer: permissions}
	w := monitorRequest(h, "/channel-monitors", service.RoleUser, 42)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	var body struct {
		Data struct {
			Items []channelMonitorUserListItem `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 2)
	require.EqualValues(t, 1, body.Data.Items[0].ID)
	require.EqualValues(t, 5, body.Data.Items[1].ID)
	require.NotContains(t, w.Body.String(), "private monitor")
	require.Equal(t, []int64{42}, permissions.calls)
	w = monitorRequest(h, "/channel-monitors", service.RoleAdmin, 99)
	require.Equal(t, http.StatusOK, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 5)
	require.Equal(t, []int64{42}, permissions.calls)
}

func TestMonitorGroupAllowedNormalizesNameAndPlatform(t *testing.T) {
	require.True(t, monitorGroupAllowed([]service.Group{{Name: " openai_subscribe_50 ", Platform: "OpenAI"}}, "openai_subscribe_50", "openai"))
	require.False(t, monitorGroupAllowed([]service.Group{{Name: "openai_subscribe_50", Platform: "anthropic"}}, "openai_subscribe_50", "openai"))
}

func TestChannelMonitorUserDetailRejectsOtherGroupsAndRevokedSubscriptions(t *testing.T) {
	reader := &monitorUserReaderStub{detail: &service.UserMonitorDetail{ID: 1, Name: "private monitor", GroupName: "free_trial", Provider: "openai"}}
	permissions := &channelMonitorV2GroupAuthorizerStub{groups: []service.Group{{ID: 10, Name: "paid", Platform: "openai"}}}
	h := &ChannelMonitorUserHandler{monitorService: reader, groupAuthorizer: permissions}
	w := monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 42)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.NotContains(t, w.Body.String(), "private monitor")
	reader.detail.GroupName = "paid"
	w = monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 42)
	require.Equal(t, http.StatusOK, w.Code)
	permissions.groups = nil
	reader.calls = 0
	w = monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 42)
	require.Equal(t, http.StatusNotFound, w.Code)
	require.Zero(t, reader.calls)
	w = monitorRequest(h, "/channel-monitors", service.RoleUser, 42)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"items":[]`)
	require.Zero(t, reader.calls)
}

func TestChannelMonitorUserAuthorizationFailuresNeverReturnData(t *testing.T) {
	reader := &monitorUserReaderStub{}
	h := &ChannelMonitorUserHandler{monitorService: reader}
	for _, path := range []string{"/channel-monitors", "/channel-monitors/1/status"} {
		w := monitorRequest(h, path, service.RoleUser, 0)
		require.Equal(t, http.StatusUnauthorized, w.Code)
		w = monitorRequest(h, path, service.RoleUser, 42)
		require.Equal(t, http.StatusInternalServerError, w.Code)
	}
	h.groupAuthorizer = &channelMonitorV2GroupAuthorizerStub{err: errors.New("database unavailable")}
	w := monitorRequest(h, "/channel-monitors", service.RoleUser, 42)
	require.Equal(t, http.StatusInternalServerError, w.Code)
	require.Zero(t, reader.calls)
}

func TestChannelMonitorSharedPoolOnlyGrantsSubscribedPlatformAccess(t *testing.T) {
	reader := &monitorUserReaderStub{rows: []*service.UserMonitorView{
		{ID: 1, Name: "shared", GroupName: "source-A", Provider: "openai", ShareWithSubscriptionGroups: true},
		{ID: 2, Name: "private", GroupName: "source-A", Provider: "openai"},
		{ID: 3, Name: "different platform", GroupName: "source-A", Provider: "anthropic", ShareWithSubscriptionGroups: true},
	}, detail: &service.UserMonitorDetail{ID: 1, Name: "shared", GroupName: "source-A", Provider: "openai", ShareWithSubscriptionGroups: true}}
	permissions := &channelMonitorV2GroupAuthorizerStub{groups: []service.Group{{ID: 50, Name: "subscription-B", Platform: "openai"}}}
	h := &ChannelMonitorUserHandler{monitorService: reader, groupAuthorizer: permissions}
	w := monitorRequest(h, "/channel-monitors", service.RoleUser, 8)
	require.Equal(t, http.StatusOK, w.Code)
	var body struct {
		Data struct {
			Items []channelMonitorUserListItem `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	require.Len(t, body.Data.Items, 1)
	require.EqualValues(t, 1, body.Data.Items[0].ID)
	require.Equal(t, []int64{50}, body.Data.Items[0].VisibleGroupIDs)
	require.True(t, body.Data.Items[0].ShareWithSubscriptionGroups)
	w = monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 8)
	require.Equal(t, http.StatusOK, w.Code)
	reader.detail.ShareWithSubscriptionGroups = false
	w = monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 8)
	require.Equal(t, http.StatusNotFound, w.Code)
	reader.detail.ShareWithSubscriptionGroups = true
	permissions.groups = nil
	w = monitorRequest(h, "/channel-monitors/1/status", service.RoleUser, 8)
	require.Equal(t, http.StatusNotFound, w.Code)
	w = monitorRequest(h, "/channel-monitors", service.RoleUser, 8)
	require.Contains(t, w.Body.String(), `"items":[]`)
}
