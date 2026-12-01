package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestModelPlazaAdminOnlySetting(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyModelPlazaEnabled: "true",
	})
	for _, enabled := range []bool{true, false} {
		rec := doUpdateSettings(t, h, map[string]any{"model_plaza_admin_only": enabled}, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var body struct {
			Data map[string]any `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, enabled, body.Data["model_plaza_admin_only"])

		// Saving unrelated fields must preserve the visibility choice.
		rec = doUpdateSettings(t, h, map[string]any{"site_name": "GanglAPI"}, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Equal(t, enabled, repo.values[service.SettingKeyModelPlazaAdminOnly] == "true")

		// The choice must also survive reopening the settings page.
		read := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(read)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
		h.GetSettings(c)
		require.Equal(t, http.StatusOK, read.Code, read.Body.String())
		require.NoError(t, json.Unmarshal(read.Body.Bytes(), &body))
		require.Equal(t, enabled, body.Data["model_plaza_admin_only"])
	}
}
