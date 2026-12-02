package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ImportSiteArchive inspects a Notion export, or uploads selected page images.
// The document setting is never published by this endpoint.
func (h *SettingHandler) ImportSiteArchive(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.MaxSiteArchiveBytes+(128<<10))
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
		response.BadRequest(c, "请选择不超过 20 MB 的 ZIP 文件")
		return
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	f, header, err := c.Request.FormFile("archive")
	if err != nil {
		response.BadRequest(c, "请选择 Notion 导出的 ZIP 文件")
		return
	}
	defer func() { _ = f.Close() }()
	if !strings.HasSuffix(strings.ToLower(header.Filename), ".zip") {
		response.BadRequest(c, "请选择 ZIP 文件")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(f, service.MaxSiteArchiveBytes+1))
	if err != nil || len(raw) > service.MaxSiteArchiveBytes {
		response.BadRequest(c, "ZIP 文件不能超过 20 MB")
		return
	}
	refs := []string{}
	if value := c.PostForm("image_refs"); value != "" {
		if len(value) > 64<<10 || json.Unmarshal([]byte(value), &refs) != nil {
			response.BadRequest(c, "无效的图片引用列表")
			return
		}
	}
	result, err := h.settingService.ImportSiteContentArchive(c.Request.Context(), raw, c.PostForm("kind"), c.PostForm("document_path"), refs)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, result)
}
