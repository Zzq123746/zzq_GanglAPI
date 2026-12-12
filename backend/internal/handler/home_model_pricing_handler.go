package handler

import (
	"log/slog"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/antigravity"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

// Home cards compare the account's plaza pricing with the catalog reference.
type homePricingModel struct {
	modelPlazaModel
	Created int64 `json:"created,omitempty"`
}

// Use the model catalog, not the date a price or monitor was configured.
var homeModelDates = func() map[string]int64 {
	dates := make(map[string]int64)
	add := func(id, created string) {
		if date, err := time.Parse(time.RFC3339, created); err == nil {
			dates[id] = date.Unix()
		}
	}
	for _, m := range antigravity.DefaultModels() {
		add(m.ID, m.CreatedAt)
	}
	for _, m := range claude.DefaultModels {
		add(m.ID, m.CreatedAt)
	}
	for _, m := range openai.DefaultModels {
		dates[m.ID] = m.Created
	}
	return dates
}()

func homeModelCreated(name string) int64 {
	id := strings.ToLower(strings.TrimSpace(name))
	return homeModelDates[id[strings.LastIndexByte(id, '/')+1:]]
}

type homePricingGroup struct {
	ID                   int64              `json:"id"`
	Name                 string             `json:"name"`
	Platform             string             `json:"platform"`
	RateMultiplier       float64            `json:"rate_multiplier"`
	UserRateMultiplier   *float64           `json:"user_rate_multiplier,omitempty"`
	ImageRateIndependent bool               `json:"image_rate_independent"`
	ImageRateMultiplier  float64            `json:"image_rate_multiplier"`
	VideoRateIndependent bool               `json:"video_rate_independent"`
	VideoRateMultiplier  float64            `json:"video_rate_multiplier"`
	PeakRateEnabled      bool               `json:"peak_rate_enabled"`
	Models               []homePricingModel `json:"models"`
}

const maxHomeReferenceModels = 32

type homePricingResponse struct {
	Groups          []homePricingGroup                    `json:"groups"`
	OfficialPricing map[string]*modelPlazaOfficialPricing `json:"official_pricing,omitempty"`
}

// GetHomePricing serves homepage prices even when the Model Plaza page is
// administrator-only. Signed-in users can browse all configured prices without
// group membership; API-key binding and gateway access keep their own checks.
// Optional "models" query parameters request exact catalog references by model ID,
// including models with no publicly offered site price.
func (h *ModelPlazaHandler) GetHomePricing(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if h.settingService == nil {
		response.NotFound(c, "Model pricing is not enabled")
		return
	}
	rt := h.settingService.GetModelPlazaRuntime(c.Request.Context())
	if !rt.Enabled {
		response.NotFound(c, "Model pricing is not enabled")
		return
	}
	if _, authed := middleware.GetAuthSubjectFromContext(c); rt.RequireAuth && !authed {
		response.Unauthorized(c, "Authentication required")
		return
	}
	names := queryList(c, "models")
	if len(names) > maxHomeReferenceModels {
		response.BadRequest(c, "Up to 32 reference models may be requested")
		return
	}
	for _, name := range names {
		if len(name) > 128 {
			response.BadRequest(c, "Reference model IDs must be at most 128 bytes")
			return
		}
	}
	groups, err := h.homePricingGroups(c)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	result := make([]homePricingGroup, 0, len(groups))
	for _, group := range groups {
		models := make([]homePricingModel, 0, len(group.Models))
		for _, model := range group.Models {
			models = append(models, homePricingModel{modelPlazaModel: model, Created: homeModelCreated(model.Name)})
		}
		result = append(result, homePricingGroup{
			ID: group.ID, Name: group.Name, Platform: group.Platform,
			RateMultiplier: group.RateMultiplier, UserRateMultiplier: group.UserRateMultiplier,
			ImageRateIndependent: group.ImageRateIndependent, ImageRateMultiplier: group.ImageRateMultiplier,
			VideoRateIndependent: group.VideoRateIndependent, VideoRateMultiplier: group.VideoRateMultiplier,
			PeakRateEnabled: group.PeakRateEnabled, Models: models,
		})
	}
	references := make(map[string]*modelPlazaOfficialPricing, len(names))
	for _, name := range names {
		if price := h.plazaService.HomeOfficialPricing(name); price != nil {
			references[name] = toModelPlazaOfficialPricing(price)
		}
	}
	response.Success(c, homePricingResponse{Groups: result, OfficialPricing: references})
}

// Homepage prices are a catalog for prospective subscribers, not a list of
// groups the viewer can already use. Anonymous visibility remains unchanged.
func (h *ModelPlazaHandler) homePricingGroups(c *gin.Context) ([]modelPlazaGroup, error) {
	subject, authenticated := middleware.GetAuthSubjectFromContext(c)
	if !authenticated {
		return h.visibleGroups(c)
	}
	groups, err := h.plazaService.ListGroups(c.Request.Context())
	if err != nil {
		return nil, err
	}
	var userRates map[int64]float64
	if h.apiKeyService != nil {
		userRates, err = h.apiKeyService.GetUserGroupRates(c.Request.Context(), subject.UserID)
		if err != nil {
			slog.Warn("home_pricing_user_rates_failed", "error", err, "user_id", subject.UserID)
			userRates = nil
		}
	}
	c.Writer.Header().Add("Vary", "Accept-Language")
	return toLocalizedModelPlazaGroups(groups, userRates, c.GetHeader("Accept-Language")), nil
}
