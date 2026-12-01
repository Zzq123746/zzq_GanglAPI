//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestSiteContentPublicSettingsAndInjection(t *testing.T) {
	docs := "# API 文档\n\n</script><script>alert(1)</script>"
	faq := "## Question\nAnswer with `code`"
	repo := &settingPublicRepoStub{values: map[string]string{SettingKeyAPIDocsContent: docs, SettingKeyFAQContent: faq}}
	svc := NewSettingService(repo, &config.Config{})
	settings, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, docs, settings.APIDocsContent)
	require.Equal(t, faq, settings.FAQContent)
	payload, err := svc.GetPublicSettingsForInjection(context.Background())
	require.NoError(t, err)
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "</script>")
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, docs, decoded["api_docs_content"])
	require.Equal(t, faq, decoded["faq_content"])
}

func TestSiteContentValidationBounds(t *testing.T) {
	require.NoError(t, validateSiteContent(strings.Repeat("a", MaxAPIDocsContentBytes), strings.Repeat("a", MaxFAQContentBytes)))
	require.NoError(t, validateSiteContent("", ""))
	require.Error(t, validateSiteContent(string([]byte{0xff}), ""))
	require.Error(t, validateSiteContent("", strings.Repeat("a", MaxFAQContentBytes+1)))
}
