//go:build unit

package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type plazaAccessSettings struct {
	service.SettingRepository
	values map[string]string
}

func (s plazaAccessSettings) GetMultiple(_ context.Context, keys []string) (map[string]string, error) {
	result := make(map[string]string, len(keys))
	for _, key := range keys {
		result[key] = s.values[key]
	}
	return result, nil
}

type plazaAccessUsers struct{ service.UserRepository }

func (plazaAccessUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id}, nil
}

type plazaAccessSubscriptions struct {
	service.UserSubscriptionRepository
}

func (plazaAccessSubscriptions) ListActiveByUserID(context.Context, int64) ([]service.UserSubscription, error) {
	return nil, nil
}

func TestModelPlazaAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tt := range []struct {
		name                                           string
		enabled, adminOnly, requireAuth, authenticated bool
		role                                           string
		status                                         int
	}{
		{"disabled for admin", false, true, true, true, service.RoleAdmin, http.StatusNotFound},
		{"admin only blocks anonymous", true, true, false, false, "", http.StatusForbidden},
		{"admin only blocks user", true, true, false, true, service.RoleUser, http.StatusForbidden},
		{"admin only blocks user with login required", true, true, true, true, service.RoleUser, http.StatusForbidden},
		{"admin only blocks missing role", true, true, false, true, "", http.StatusForbidden},
		{"admin only requires identity", true, true, false, false, service.RoleAdmin, http.StatusForbidden},
		{"admin allowed", true, true, true, true, service.RoleAdmin, http.StatusOK},
		{"public allows anonymous", true, false, false, false, "", http.StatusOK},
		{"login required blocks anonymous", true, false, true, false, "", http.StatusUnauthorized},
		{"user allowed when restriction off", true, false, true, true, service.RoleUser, http.StatusOK},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &config.Config{}
			h := NewModelPlazaHandler(
				service.NewModelPlazaService(plazaVaryChannelRepo{}, plazaVaryGroupRepo{}, nil, nil, nil),
				service.NewAPIKeyService(nil, plazaAccessUsers{}, nil, plazaAccessSubscriptions{}, nil, nil, cfg),
				service.NewSettingService(plazaAccessSettings{values: map[string]string{
					service.SettingKeyModelPlazaEnabled:     strconv.FormatBool(tt.enabled),
					service.SettingKeyModelPlazaAdminOnly:   strconv.FormatBool(tt.adminOnly),
					service.SettingKeyModelPlazaRequireAuth: strconv.FormatBool(tt.requireAuth),
				}}, cfg),
			)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-plaza", nil)
			if tt.authenticated {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			}
			if tt.role != "" {
				c.Set(string(middleware.ContextKeyUserRole), tt.role)
			}
			h.Get(c)
			require.Equal(t, tt.status, w.Code, w.Body.String())
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
			if tt.status != http.StatusOK {
				require.NotContains(t, w.Body.String(), `"groups"`)
			}
		})
	}
}
