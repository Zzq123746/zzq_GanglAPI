package admin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSiteArchiveHandlerInspectionDoesNotPublish(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	t.Setenv("DATA_DIR", root)
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	f, err := z.Create("Guide.md")
	require.NoError(t, err)
	_, err = f.Write([]byte("# Guide\n\n![image](Guide/image.png)"))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("archive", "Notion.zip")
	require.NoError(t, err)
	_, err = file.Write(archive.Bytes())
	require.NoError(t, err)
	require.NoError(t, form.WriteField("kind", "docs"))
	require.NoError(t, form.Close())
	h := NewSettingHandler(service.NewSettingService(nil, nil), nil, nil, nil, nil, nil, nil)
	r := gin.New()
	r.POST("/archive", h.ImportSiteArchive)
	request := httptest.NewRequest(http.MethodPost, "/archive", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	response := httptest.NewRecorder()
	r.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result struct {
		Data service.SiteArchiveResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Data.Documents, 1)
	require.Equal(t, "Guide.md", result.Data.Documents[0].Path)
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries)
}
