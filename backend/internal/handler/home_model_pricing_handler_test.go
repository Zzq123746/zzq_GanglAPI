//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type homePricingChannels struct {
	service.ChannelRepository
	channels []service.Channel
}

func (r *homePricingChannels) ListAll(context.Context) ([]service.Channel, error) {
	return r.channels, nil
}

type homePricingGroups struct{ service.GroupRepository }

func (homePricingGroups) ListActive(context.Context) ([]service.Group, error) {
	return []service.Group{
		{ID: 1, Name: "Standard", Platform: "openai", Status: service.StatusActive, RateMultiplier: 2, Description: "plaza-only description"},
		{ID: 2, Name: "Exclusive", Platform: "openai", Status: service.StatusActive, RateMultiplier: .5, IsExclusive: true},
		{ID: 3, Name: "Subscription", Platform: "openai", Status: service.StatusActive, RateMultiplier: 1, IsExclusive: true, SubscriptionType: service.SubscriptionTypeSubscription},
	}, nil
}

type homePricingUnassignedUser struct {
	service.UserRepository
	restrictPublic bool
}

func (r homePricingUnassignedUser) GetByID(_ context.Context, id int64) (*service.User, error) {
	return &service.User{ID: id, Status: service.StatusActive, AllowedGroups: []int64{}, RestrictPublicGroups: r.restrictPublic}, nil
}

func TestHomeModelPricingDoesNotRequireGroupOrSubscriptionMembership(t *testing.T) {
	for _, restricted := range []bool{false, true} {
		t.Run(fmt.Sprintf("restrict_public_groups=%t", restricted), func(t *testing.T) {
			cfg := &config.Config{}
			channels := &homePricingChannels{channels: []service.Channel{{
				ID: 1, Name: "Configured prices", Status: service.StatusActive, GroupIDs: []int64{1, 2, 3},
				ModelPricing: []service.ChannelModelPricing{{Platform: "openai", Models: []string{"gpt-6-astra"},
					BillingMode: service.BillingModeToken, InputPrice: testPtr(1e-6), OutputPrice: testPtr(5e-6)}},
			}}}
			keys := service.NewAPIKeyService(nil, homePricingUnassignedUser{restrictPublic: restricted}, homePricingGroups{}, plazaAccessSubscriptions{}, nil, nil, cfg)
			h := NewModelPlazaHandler(service.NewModelPlazaService(channels, homePricingGroups{}, nil, service.NewBillingService(cfg, nil), nil), keys,
				service.NewSettingService(plazaAccessSettings{values: map[string]string{
					service.SettingKeyModelPlazaEnabled: "true", service.SettingKeyModelPlazaRequireAuth: "true", service.SettingKeyModelPlazaAdminOnly: "true",
				}}, cfg))
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/home/model-pricing", nil)
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 8})
			c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
			h.GetHomePricing(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var body struct {
				Data homePricingResponse `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			require.Len(t, body.Data.Groups, 3, "every signed-in account can browse configured homepage prices")
			for _, group := range body.Data.Groups {
				require.Len(t, group.Models, 1)
				require.Positive(t, group.Models[0].Created)
				require.NotNil(t, group.Models[0].Pricing)
				require.Equal(t, 1e-6, *group.Models[0].Pricing.InputPrice)
				require.Equal(t, 5e-6, *group.Models[0].Pricing.OutputPrice)
				require.Nil(t, group.UserRateMultiplier)
			}
			// Browsing prices must not grant API-key binding or monitor access.
			available, err := keys.GetAvailableGroups(context.Background(), 8)
			require.NoError(t, err)
			if restricted {
				require.Empty(t, available)
			} else {
				require.Len(t, available, 1)
				require.EqualValues(t, 1, available[0].ID)
			}
			monitorGroups, err := keys.GetSubscribedMonitorGroups(context.Background(), 8)
			require.NoError(t, err)
			require.Empty(t, monitorGroups)
		})
	}
}

func TestHomeModelCreated(t *testing.T) {
	require.Greater(t, homeModelCreated("openai/GPT-6.2-sol"), homeModelCreated("gpt-6-astra"))
	require.Positive(t, homeModelCreated("claude-opus-4-7"))
	require.Positive(t, homeModelCreated("gemini-3.8-flash"))
	require.Zero(t, homeModelCreated("custom"))
}

type homePricingRates struct {
	service.UserGroupRateRepository
}

func (homePricingRates) GetByUserID(context.Context, int64) (map[int64]float64, error) {
	return map[int64]float64{1: .75}, nil
}

func TestHomeModelPricingSharesPricesWithoutGrantingPlazaAccess(t *testing.T) {
	gin.SetMode(gin.TestMode)
	values := map[string]string{service.SettingKeyModelPlazaEnabled: "true", service.SettingKeyModelPlazaAdminOnly: "true"}
	channels := &homePricingChannels{channels: []service.Channel{{
		ID: 1, Name: "Models", Status: service.StatusActive, GroupIDs: []int64{1, 2},
		ModelPricing: []service.ChannelModelPricing{{
			Platform: "openai", Models: []string{"gpt-6-astra"}, BillingMode: service.BillingModeToken,
			InputPrice: testPtr(2e-6), OutputPrice: testPtr(8e-6), CacheReadPrice: testPtr(.2e-6),
			Intervals: []service.PricingInterval{{MinTokens: 0, MaxTokens: testIntPtr(272000)}, {MinTokens: 272000, InputPrice: testPtr(4e-6)}},
		}},
	}}}
	cfg := &config.Config{}
	h := NewModelPlazaHandler(
		service.NewModelPlazaService(channels, homePricingGroups{}, nil, service.NewBillingService(cfg, nil), nil),
		service.NewAPIKeyService(nil, plazaAccessUsers{}, nil, plazaAccessSubscriptions{}, homePricingRates{}, nil, cfg),
		service.NewSettingService(plazaAccessSettings{values: values}, cfg),
	)
	request := func(role string, handler gin.HandlerFunc, models ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/home/model-pricing", nil)
		query := c.Request.URL.Query()
		for _, model := range models {
			query.Add("models", model)
		}
		c.Request.URL.RawQuery = query.Encode()
		if role != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 1})
			c.Set(string(middleware.ContextKeyUserRole), role)
		}
		handler(c)
		return w
	}
	var expectedPricing *userSupportedModelPricing
	for _, role := range []string{service.RoleUser, service.RoleAdmin, ""} {
		t.Run(role, func(t *testing.T) {
			w := request(role, h.GetHomePricing, "gpt-6-astra,gpt-6.1-terra", "claude-fictitious-model")
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
			var body struct {
				Data homePricingResponse `json:"data"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
			if role == "" {
				require.Len(t, body.Data.Groups, 1, "anonymous visibility continues to follow the public catalog policy")
			} else {
				require.Len(t, body.Data.Groups, 2, "signed-in viewers do not need group grants to see homepage prices")
			}
			var group homePricingGroup
			for _, candidate := range body.Data.Groups {
				if candidate.ID == 1 {
					group = candidate
					break
				}
			}
			require.Equal(t, int64(1), group.ID)
			require.Len(t, group.Models, 1)
			require.Equal(t, 2e-6, *group.Models[0].Pricing.InputPrice)
			require.Len(t, body.Data.OfficialPricing, 2)
			require.Equal(t, 10e-6, *body.Data.OfficialPricing["gpt-6-astra"].InputPrice)
			require.Equal(t, 1e-6, *body.Data.OfficialPricing["gpt-6.1-terra"].InputPrice)
			require.NotContains(t, body.Data.OfficialPricing, "claude-fictitious-model")
			if role != "" {
				require.Equal(t, .75, *group.UserRateMultiplier)
			} else {
				require.Nil(t, group.UserRateMultiplier)
			}
			expectedPricing = group.Models[0].Pricing
			for _, field := range []string{`"description"`, `"is_exclusive"`, `"subscription_type"`} {
				require.NotContains(t, w.Body.String(), field)
			}
		})
	}
	require.Equal(t, http.StatusForbidden, request(service.RoleUser, h.Get).Code)
	w := request(service.RoleAdmin, h.Get)
	require.Equal(t, http.StatusOK, w.Code)
	var plaza struct {
		Data modelPlazaResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &plaza))
	require.Equal(t, expectedPricing, plaza.Data.Groups[0].Models[0].Pricing)
	var liveHome struct {
		Data homePricingResponse `json:"data"`
	}
	require.NoError(t, json.Unmarshal(request(service.RoleUser, h.GetHomePricing).Body.Bytes(), &liveHome))
	require.Equal(t, plaza.Data.Groups[0].Models[0].OfficialPricing, liveHome.Data.Groups[0].Models[0].OfficialPricing)

	// Editing channel pricing reaches the next home request without a separate copy.
	channels.channels[0].ModelPricing[0].InputPrice = testPtr(3e-6)
	w = request(service.RoleUser, h.GetHomePricing)
	require.Contains(t, w.Body.String(), `"input_price":0.000003`)

	// Homepage models are not limited by the old editorial reference list.
	channels.channels[0].ModelPricing[0].Models = []string{"gpt-6.2-astra", "gpt-6.2-sol", "custom-model"}
	for i := 0; i < 40; i++ {
		channels.channels[0].ModelPricing[0].Models = append(channels.channels[0].ModelPricing[0].Models, fmt.Sprintf("extra-model-%d", i))
	}
	require.NoError(t, json.Unmarshal(request(service.RoleUser, h.GetHomePricing).Body.Bytes(), &liveHome))
	require.NoError(t, json.Unmarshal(request(service.RoleAdmin, h.Get).Body.Bytes(), &plaza))
	require.Len(t, liveHome.Data.Groups[0].Models, 43)
	for i, item := range plaza.Data.Groups[0].Models {
		actual := liveHome.Data.Groups[0].Models[i]
		require.Equal(t, item.Name, actual.Name)
		require.Equal(t, item.Platform, actual.Platform)
		require.Equal(t, item.Pricing, actual.Pricing)
		require.Equal(t, item.OfficialPricing, actual.OfficialPricing)
	}
	require.NotContains(t, request(service.RoleUser, h.GetHomePricing).Body.String(), "gpt-6-astra")
	channels.channels[0].Status = service.StatusDisabled
	require.NoError(t, json.Unmarshal(request(service.RoleUser, h.GetHomePricing).Body.Bytes(), &liveHome))
	require.Empty(t, liveHome.Data.Groups)
	require.Equal(t, http.StatusBadRequest, request(service.RoleUser, h.GetHomePricing, strings.Repeat("a,", maxHomeReferenceModels+1)).Code)
	values[service.SettingKeyModelPlazaRequireAuth] = "true"
	require.Equal(t, http.StatusUnauthorized, request("", h.GetHomePricing, "gpt-6.1-terra").Code)
	require.Equal(t, http.StatusOK, request(service.RoleUser, h.GetHomePricing).Code)
	values[service.SettingKeyModelPlazaEnabled] = "false"
	require.Equal(t, http.StatusNotFound, request(service.RoleAdmin, h.GetHomePricing).Code)
}

func testIntPtr(value int) *int { return &value }
