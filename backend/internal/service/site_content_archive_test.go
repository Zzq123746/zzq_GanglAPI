package service

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func siteArchiveFixture(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func sitePNGFixture(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 120, A: 255})
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func TestSiteArchiveImportKeepsImagesAndDocuments(t *testing.T) {
	root := t.TempDir()
	t.Setenv("DATA_DIR", root)
	img := sitePNGFixture(t)
	content := "# Doc\n\n![图](API%20Guide/picture%201.png)"
	raw := siteArchiveFixture(t, map[string][]byte{"API Guide.md": []byte(content), "API Guide/picture 1.png": img, "Other.md": []byte("# Other")})
	svc := &SettingService{}
	preview, err := svc.ImportSiteContentArchive(context.Background(), raw, "docs", "", nil)
	require.NoError(t, err)
	require.Len(t, preview.Documents, 2)
	require.Equal(t, content, preview.Documents[0].Content)
	_, err = os.Stat(filepath.Join(root, "site-content"))
	require.True(t, os.IsNotExist(err), "inspection must not write files")
	result, err := svc.ImportSiteContentArchive(context.Background(), raw, "docs", "API Guide.md", []string{"API%20Guide/picture%201.png"})
	require.NoError(t, err)
	require.Equal(t, 1, result.ImageCount)
	require.Equal(t, content, result.Content)
	id := strings.TrimPrefix(result.Images["API%20Guide/picture%201.png"], "/api/v1/settings/site-content/images/")
	f, mime, err := OpenSiteContentImage(id)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, f.Close()) })
	require.Equal(t, "image/png", mime)
	saved, err := io.ReadAll(f)
	require.NoError(t, err)
	require.Equal(t, img, saved)
	// Images survive a fresh service and retries produce the same URLs.
	again, err := (&SettingService{}).ImportSiteContentArchive(context.Background(), raw, "docs", "API Guide.md", []string{"API%20Guide/picture%201.png"})
	require.NoError(t, err)
	require.Equal(t, result.Images, again.Images)
	files, err := os.ReadDir(filepath.Join(root, "site-content", "images"))
	require.NoError(t, err)
	require.Len(t, files, 1)
}

func TestSiteArchiveValidationBeforeImageWrites(t *testing.T) {
	for name, files := range map[string]map[string][]byte{
		"traversal":                 {"../bad.md": []byte("# bad")},
		"absolute":                  {"/bad.md": []byte("# bad")},
		"windows":                   {"C:\\bad.md": []byte("# bad")},
		"duplicate normalized path": {"a.md": []byte("one"), "./a.md": []byte("two")},
		"no markdown":               {"index.html": []byte("<h1>HTML</h1>")},
		"invalid UTF8":              {"a.md": {0xff, 0xfe}},
		"large document":            {"a.md": bytes.Repeat([]byte("a"), MaxAPIDocsContentBytes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("DATA_DIR", root)
			_, err := (&SettingService{}).ImportSiteContentArchive(context.Background(), siteArchiveFixture(t, files), "docs", "", nil)
			require.Error(t, err)
			entries, err := os.ReadDir(root)
			require.NoError(t, err)
			require.Empty(t, entries)
		})
	}
	root := t.TempDir()
	t.Setenv("DATA_DIR", root)
	raw := siteArchiveFixture(t, map[string][]byte{"a.md": []byte("# Doc"), "valid.png": sitePNGFixture(t), "evil.svg": []byte(`<svg onload="alert(1)"></svg>`)})
	for _, refs := range [][]string{{"valid.png", "missing.png"}, {"valid.png", "evil.svg"}, {"../secret.png"}, {"%2e%2e/secret.png"}, {"https://example.com/image.png"}, {"/tmp/image.png"}} {
		_, err := (&SettingService{}).ImportSiteContentArchive(context.Background(), raw, "docs", "a.md", refs)
		require.Error(t, err)
	}
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, entries)
	_, _, err = OpenSiteContentImage("../../secret.png")
	require.Error(t, err)
}

func TestSiteArchiveLimitsAndRelativePaths(t *testing.T) {
	svc := &SettingService{}
	_, err := svc.ImportSiteContentArchive(context.Background(), []byte("not zip"), "docs", "", nil)
	require.Error(t, err)
	_, err = svc.ImportSiteContentArchive(context.Background(), make([]byte, MaxSiteArchiveBytes+1), "docs", "", nil)
	require.Error(t, err)
	files := map[string][]byte{"a.md": []byte("# API")}
	for i := 0; i < maxSiteArchiveEntries; i++ {
		files[strings.Repeat("a", i+1)+".txt"] = []byte{}
	}
	_, err = svc.ImportSiteContentArchive(context.Background(), siteArchiveFixture(t, files), "docs", "", nil)
	require.Error(t, err)
	large := siteArchiveFixture(t, map[string][]byte{"a.md": []byte("# API"), "huge.bin": bytes.Repeat([]byte{0}, maxSiteArchiveExpandedBytes+1)})
	_, err = svc.ImportSiteContentArchive(context.Background(), large, "docs", "", nil)
	require.Error(t, err)
	name, err := resolveSiteArchiveImage("pages/Guide.md", "../Images/pic%20%281%29.png")
	require.NoError(t, err)
	require.Equal(t, "Images/pic (1).png", name)
	text := siteArchiveFixture(t, map[string][]byte{"a.md": []byte(strings.Repeat("a", MaxFAQContentBytes+1))})
	_, err = svc.ImportSiteContentArchive(context.Background(), text, "faq", "a.md", nil)
	require.Error(t, err)
}
