//go:build unit

package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type revokePackRepo struct {
	service.UserSubscriptionRepository
	sub service.UserSubscription
}

func (r *revokePackRepo) GetByIDForUpdate(context.Context, int64) (*service.UserSubscription, error) {
	sub := r.sub
	return &sub, nil
}

func (r *revokePackRepo) Update(_ context.Context, sub *service.UserSubscription) error {
	r.sub = *sub
	return nil
}

func TestSubscriptionPackRevokeRequiresAdminSession(t *testing.T) {
	now := time.Now()
	repo := &revokePackRepo{sub: service.UserSubscription{
		ID: 1, UserID: 42, GroupID: 7, Status: service.SubscriptionStatusActive, ExpiresAt: now.Add(2 * time.Hour),
		QuotaPacks: []service.SubscriptionQuotaPack{
			{OrderID: 200, StartsAt: now, ExpiresAt: now.Add(2 * time.Hour), AmountUSD: 50},
			{OrderID: 100, StartsAt: now, ExpiresAt: now.Add(time.Hour), AmountUSD: 50, UsedUSD: 33.81},
		},
	}}
	svc := service.NewSubscriptionService(nil, repo, nil, nil, nil)
	defer svc.Stop()
	h := NewSubscriptionHandler(svc)
	require.Empty(t, dto.UserSubscriptionFromService(&repo.sub).PackSummary.Packs[1].PackKey)
	key := dto.UserSubscriptionFromServiceAdmin(&repo.sub).PackSummary.Packs[1].PackKey
	require.NotEmpty(t, key)
	revoke := func(role, method string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
		c.Params = gin.Params{{Key: "id", Value: "1"}, {Key: "pack_key", Value: key}}
		c.Set(string(middleware.ContextKeyUserRole), role)
		c.Set("auth_method", method)
		h.RevokePack(c)
		return w.Code
	}
	require.Equal(t, http.StatusForbidden, revoke(service.RoleUser, service.AuditAuthMethodJWT))
	require.Equal(t, http.StatusForbidden, revoke(service.RoleAdmin, "admin_api_key"))
	require.Len(t, repo.sub.QuotaPacks, 2)
	require.Equal(t, http.StatusOK, revoke(service.RoleAdmin, service.AuditAuthMethodJWT))
	require.Len(t, repo.sub.QuotaPacks, 1)
	require.Equal(t, int64(100), repo.sub.QuotaPacks[0].OrderID)
	require.Equal(t, 16.19, repo.sub.PackTotalsAt(now).RemainingUSD)
	require.Equal(t, http.StatusConflict, revoke(service.RoleAdmin, service.AuditAuthMethodJWT))
}
