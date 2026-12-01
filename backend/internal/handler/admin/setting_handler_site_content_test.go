package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSiteContentSettingsSavePreserveAndClear(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{service.SettingKeySiteName: "GanglAPI"})
	docs := "# API 文档\n\n```bash\ncurl $BASE_URL/v1/responses\n```"
	faq := "## 如何获取密钥？\n\n进入控制台创建。"
	rec := doUpdateSettings(t, h, map[string]any{"api_docs_content": docs, "faq_content": faq}, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, docs, repo.values[service.SettingKeyAPIDocsContent])
	require.Equal(t, faq, repo.values[service.SettingKeyFAQContent])
	var body struct {
		Data map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, docs, body.Data["api_docs_content"])
	require.Equal(t, faq, body.Data["faq_content"])

	// Older clients saving unrelated settings must not erase imported documents.
	rec = doUpdateSettings(t, h, map[string]any{"site_name": "Renamed"}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, docs, repo.values[service.SettingKeyAPIDocsContent])
	require.Equal(t, faq, repo.values[service.SettingKeyFAQContent])

	rec = doUpdateSettings(t, h, map[string]any{"api_docs_content": "", "faq_content": ""}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Empty(t, repo.values[service.SettingKeyAPIDocsContent])
	require.Empty(t, repo.values[service.SettingKeyFAQContent])
}

func TestSiteContentSettingsRejectOversizedPayloadWithoutWriting(t *testing.T) {
	for _, field := range []struct {
		key   string
		limit int
	}{
		{service.SettingKeyAPIDocsContent, service.MaxAPIDocsContentBytes},
		{service.SettingKeyFAQContent, service.MaxFAQContentBytes},
	} {
		t.Run(field.key, func(t *testing.T) {
			h, repo := newStepUpSwitchTestHandler(t, map[string]string{field.key: "keep me"})
			rec := doUpdateSettings(t, h, map[string]any{field.key: strings.Repeat("中", field.limit/3+1)}, nil)
			require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
			require.Equal(t, "keep me", repo.values[field.key])
		})
	}
}
