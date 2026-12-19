package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

func (h *UserHandler) GetReferrals(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	page, size := response.ParsePagination(c)
	d, err := h.affiliateService.ReferralDashboard(c.Request.Context(), subject.UserID, "", page, size)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, d)
}

func (h *UserHandler) BindReferral(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req struct {
		Code string `json:"code" binding:"required,max=32"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid invite code")
		return
	}
	if err := h.affiliateService.BindSubscriptionInviter(c.Request.Context(), subject.UserID, req.Code); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"bound": true})
}

func (h *UserHandler) ClaimReferral(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req struct {
		Invitee int64 `json:"invitee_id" binding:"gt=0"`
		Order   int64 `json:"order_id" binding:"gt=0"`
	}
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "Invalid reward or subscription")
		return
	}
	if err := h.affiliateService.Referrals.Claim(c.Request.Context(), subject.UserID, req.Invitee, req.Order); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"claimed": true})
}
