package handler

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSiteContentImageServing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	root := t.TempDir()
	t.Setenv("DATA_DIR", root)
	data := []byte("test image")
	id := fmt.Sprintf("%x.png", sha256.Sum256(data))
	dir := filepath.Join(root, "site-content", "images")
	require.NoError(t, os.MkdirAll(dir, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, id), data, 0600))
	r := gin.New()
	h := &SettingHandler{}
	r.GET("/images/:id", h.GetSiteContentImage)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/images/"+id, nil))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, data, w.Body.Bytes())
	require.Equal(t, "image/png", w.Header().Get("Content-Type"))
	require.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	request := httptest.NewRequest("GET", "/images/"+id, nil)
	request.Header.Set("If-None-Match", w.Header().Get("ETag"))
	w = httptest.NewRecorder()
	r.ServeHTTP(w, request)
	require.Equal(t, http.StatusNotModified, w.Code)
	for _, name := range []string{"secret.svg", strings.Repeat("a", 64) + ".png", "../config.yaml"} {
		w = httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/images/"+name, nil))
		require.Equal(t, http.StatusNotFound, w.Code)
	}
}
