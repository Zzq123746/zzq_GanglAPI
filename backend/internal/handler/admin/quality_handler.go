package admin

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func qualityID(v string) int64 { n, _ := strconv.ParseInt(v, 10, 64); return n }

func (h *ScheduledTestHandler) QualityLimits(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Administrator access required")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	if h.probes != nil && h.probes.Quality != nil {
		if limits := h.probes.Quality.Limits(); limits != nil {
			c.JSON(http.StatusOK, limits)
			return
		}
	}
	response.InternalError(c, "质量调度状态暂不可用")
}

func (h *ScheduledTestHandler) Quality(c *gin.Context) {
	ctx := c.Request.Context()
	if adminaccess.RestrictedFromContext(ctx) != nil {
		response.Forbidden(c, "Administrator access required")
		return
	}
	if h.probes == nil || h.probes.Quality == nil {
		response.InternalError(c, "质量服务尚未启动")
		return
	}
	s := h.probes.Quality
	var err error
	switch c.Request.Method {
	case http.MethodPut:
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
		var v struct {
			Config   service.QualityConfig
			Revision int64
		}
		if err = c.ShouldBindJSON(&v); err == nil {
			err = s.Configure(ctx, v.Config, v.Revision)
		}
	case http.MethodPost:
		if c.ContentType() == "multipart/form-data" {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 25<<20)
			f, header, e := c.Request.FormFile("file")
			if e != nil {
				response.BadRequest(c, "请选择不超过 24 MB 的 MP4 视频")
				return
			}
			defer func() { _ = f.Close() }()
			var data []byte
			if data, err = io.ReadAll(f); err == nil {
				err = s.AddTemplate(ctx, service.QualityTemplate{ID: qualityID(c.PostForm("id")), Title: header.Filename, Grade: c.PostForm("grade")}, data)
			}
		} else {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
			var v service.QualityAction
			if err = c.ShouldBindJSON(&v); err == nil {
				err = s.Action(ctx, v)
			}
		}
	default:
		v, e := s.Dashboard(ctx, int(qualityID(c.Query("days"))), qualityID(c.Query("account")), qualityID(c.Query("before")), c.Query("model"), c.Query("kind"))
		if e != nil {
			response.InternalError(c, "监测数据读取失败")
			return
		}
		c.JSON(http.StatusOK, v)
		return
	}
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *ScheduledTestHandler) QualityVisibility(c *gin.Context) {
	ctx := c.Request.Context()
	if adminaccess.RestrictedFromContext(ctx) != nil {
		response.Forbidden(c, "Administrator access required")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Enabled == nil {
		response.BadRequest(c, "请明确指定用户端可见状态")
		return
	}
	if h.probes == nil || h.probes.Quality == nil || h.probes.Quality.SetGalleryEnabled(ctx, *req.Enabled) != nil {
		response.InternalError(c, "用户端展示设置保存失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"enabled": *req.Enabled})
}

func (h *ScheduledTestHandler) Gallery(c *gin.Context) {
	if h.probes == nil || h.probes.Quality == nil {
		response.InternalError(c, "监测服务未启动")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	v, err := h.probes.Quality.Gallery(c.Request.Context())
	if errors.Is(err, service.ErrQualityGalleryDisabled) {
		c.Status(http.StatusNotFound)
		return
	}
	if err != nil {
		response.InternalError(c, "作品读取失败")
		return
	}
	c.JSON(http.StatusOK, v)
}
func (h *ScheduledTestHandler) QualityMedia(admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		if admin && adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
			response.Forbidden(c, "Administrator access required")
			return
		}
		if h.probes == nil || h.probes.Quality == nil {
			c.Status(404)
			return
		}
		data, typ, err := h.probes.Quality.Media(c.Request.Context(), qualityID(c.Param("id")), c.Param("kind"), admin)
		if err != nil || len(data) == 0 {
			c.Status(404)
			return
		}
		c.Header("Cache-Control", "private, no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
		if typ == "application/octet-stream" {
			c.Header("Content-Disposition", `attachment; filename="pelican.html"`)
		}
		c.Data(200, typ, data)
	}
}
