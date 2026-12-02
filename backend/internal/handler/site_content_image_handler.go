package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GetSiteContentImage serves only raster assets imported by an administrator.
func (h *SettingHandler) GetSiteContentImage(c *gin.Context) {
	id := c.Param("id")
	f, mime, err := service.OpenSiteContentImage(id)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("Content-Type", mime)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("Cache-Control", "public, max-age=31536000, immutable")
	c.Header("ETag", `"`+id+`"`)
	http.ServeContent(c.Writer, c.Request, id, info.ModTime(), f)
}
