package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	MaxSiteArchiveBytes         = 20 << 20
	MaxSiteImageBytes           = 5 << 20
	maxSiteArchiveExpandedBytes = 64 << 20
	maxSiteArchiveEntries       = 1000
	maxSiteArchiveDocuments     = 80
	maxSiteArchiveTextBytes     = 2 << 20
	maxSiteArchiveImages        = 60
)

type SiteArchiveDocument struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type SiteArchiveResult struct {
	Documents  []SiteArchiveDocument `json:"documents,omitempty"`
	Content    string                `json:"content,omitempty"`
	Images     map[string]string     `json:"images,omitempty"`
	ImageCount int                   `json:"image_count"`
}

func siteArchiveError(message string) error {
	return infraerrors.BadRequest("INVALID_SITE_ARCHIVE", message)
}

// No archive entry is ever extracted by name. Only referenced raster images are
// written, using content hashes, after all requested files have been validated.
func (s *SettingService) ImportSiteContentArchive(ctx context.Context, raw []byte, kind, documentPath string, refs []string) (*SiteArchiveResult, error) {
	if kind != "docs" && kind != "faq" {
		return nil, siteArchiveError("请选择 API 文档或常见问题")
	}
	if len(raw) == 0 || len(raw) > MaxSiteArchiveBytes {
		return nil, siteArchiveError("ZIP 文件不能超过 20 MB")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, siteArchiveError("无法读取 ZIP，请选择 Notion 导出的 HTML 或 Markdown 压缩包")
	}
	if len(zr.File) > maxSiteArchiveEntries {
		return nil, siteArchiveError("ZIP 内文件过多，请只导出需要的页面")
	}
	files := make(map[string]*zip.File)
	var total uint64
	for _, file := range zr.File {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name := file.Name
		if !utf8.ValidString(name) || strings.ContainsAny(name, "\\\x00:") || strings.HasPrefix(name, "/") || len(name) > 2048 || file.Mode()&os.ModeSymlink != 0 {
			return nil, siteArchiveError("ZIP 中包含无效的文件路径")
		}
		for _, part := range strings.Split(name, "/") {
			if part == ".." {
				return nil, siteArchiveError("ZIP 中包含越界路径")
			}
		}
		total += file.UncompressedSize64
		if file.UncompressedSize64 > maxSiteArchiveExpandedBytes || total > maxSiteArchiveExpandedBytes {
			return nil, siteArchiveError("ZIP 解压后不能超过 64 MB，请缩小导出范围")
		}
		if file.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		name = path.Clean(name)
		if _, exists := files[name]; exists {
			return nil, siteArchiveError("ZIP 中存在重复文件路径")
		}
		files[name] = file
	}
	if documentPath == "" {
		result := &SiteArchiveResult{Documents: []SiteArchiveDocument{}}
		textBytes := 0
		for name, file := range files {
			if !isSiteDocument(name) {
				continue
			}
			if len(result.Documents) >= maxSiteArchiveDocuments {
				return nil, siteArchiveError("文档页面过多，请分批导出")
			}
			content, err := readSiteArchiveText(file, MaxAPIDocsContentBytes)
			if err != nil {
				return nil, err
			}
			textBytes += len(content)
			if textBytes > maxSiteArchiveTextBytes {
				return nil, siteArchiveError("文档文字总量超过 2 MB，请分批导出")
			}
			result.Documents = append(result.Documents, SiteArchiveDocument{Path: name, Content: content})
		}
		if len(result.Documents) == 0 {
			return nil, siteArchiveError("未找到文档，请从 Notion 选择 HTML 或 Markdown 格式导出")
		}
		sort.Slice(result.Documents, func(i, j int) bool { return result.Documents[i].Path < result.Documents[j].Path })
		return result, nil
	}
	file, exists := files[documentPath]
	if !exists || !isSiteDocument(documentPath) {
		return nil, siteArchiveError("所选文档不在压缩包中")
	}
	limit := MaxAPIDocsContentBytes
	if kind == "faq" {
		limit = MaxFAQContentBytes
	}
	content, err := readSiteArchiveText(file, limit)
	if err != nil {
		return nil, err
	}
	if len(refs) > maxSiteArchiveImages {
		return nil, siteArchiveError("每页最多导入 60 张图片")
	}
	result := &SiteArchiveResult{Content: content, Images: map[string]string{}}
	assets := map[string][]byte{}
	imageBytes := 0
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		name, err := resolveSiteArchiveImage(documentPath, ref)
		if err != nil {
			return nil, err
		}
		imgFile, found := files[name]
		if !found {
			return nil, siteArchiveError(fmt.Sprintf("图片未包含在 ZIP 中：%s。请导出时包含图片和附件。", ref))
		}
		data, err := readSiteArchiveFile(imgFile, MaxSiteImageBytes)
		if err != nil {
			return nil, err
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(data))
		ext, supported := map[string]string{"png": "png", "jpeg": "jpg", "gif": "gif", "webp": "webp"}[format]
		if err != nil || !supported || config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 25_000_000 {
			return nil, siteArchiveError(fmt.Sprintf("图片无法导入：%s。支持 PNG、JPEG、GIF、WebP，且不超过 2500 万像素。", ref))
		}
		id := fmt.Sprintf("%x.%s", sha256.Sum256(data), ext)
		if _, exists := assets[id]; !exists {
			imageBytes += len(data)
			if imageBytes > MaxSiteArchiveBytes {
				return nil, siteArchiveError("单页图片总大小不能超过 20 MB")
			}
			assets[id] = data
		}
		result.Images[ref] = "/api/v1/settings/site-content/images/" + id
	}
	// Commit files only after the entire image batch passes validation. Publishing
	// the document itself still uses the existing Save Settings action.
	if len(assets) > 0 {
		dir := siteContentImagesDir()
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, fmt.Errorf("create site content image directory: %w", err)
		}
		for id, data := range assets {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := writeSiteImage(dir, id, data); err != nil {
				return nil, err
			}
		}
	}
	result.ImageCount = len(assets)
	return result, nil
}

func isSiteDocument(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown", ".txt", ".html", ".htm":
		return true
	}
	return false
}

func readSiteArchiveFile(file *zip.File, limit int64) ([]byte, error) {
	if file.UncompressedSize64 > uint64(limit) {
		return nil, siteArchiveError(fmt.Sprintf("文件过大：%s（最多 %d KB）", file.Name, limit/1024))
	}
	r, err := file.Open()
	if err != nil {
		return nil, siteArchiveError("无法读取压缩文件")
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, siteArchiveError("文件损坏或解压后超过大小限制")
	}
	return data, nil
}

func readSiteArchiveText(file *zip.File, limit int) (string, error) {
	data, err := readSiteArchiveFile(file, int64(limit))
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", siteArchiveError("文档必须是 UTF-8 文本")
	}
	content := strings.TrimPrefix(string(data), "\uFEFF")
	return strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n"), nil
}

func resolveSiteArchiveImage(document, ref string) (string, error) {
	u, err := url.Parse(ref)
	if err != nil || u.IsAbs() || u.Host != "" || u.Path == "" || strings.HasPrefix(u.Path, "/") || strings.ContainsAny(u.Path, "\\\x00:") {
		return "", siteArchiveError("图片引用必须指向压缩包内的相对路径")
	}
	name := path.Join(path.Dir(document), u.Path)
	if name == ".." || strings.HasPrefix(name, "../") {
		return "", siteArchiveError("图片引用超出压缩包范围")
	}
	return name, nil
}

func siteContentImagesDir() string {
	base := strings.TrimSpace(os.Getenv("DATA_DIR"))
	if base == "" {
		if stat, err := os.Stat("/app/data"); err == nil && stat.IsDir() {
			base = "/app/data"
		} else {
			base = "./data"
		}
	}
	return filepath.Join(base, "site-content", "images")
}

func writeSiteImage(dir, id string, data []byte) error {
	tmp, err := os.CreateTemp(dir, ".import-*")
	if err != nil {
		return fmt.Errorf("create site content image: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, id))
}

var siteImageIDPattern = regexp.MustCompile(`^[a-f0-9]{64}\.(png|jpg|gif|webp)$`)

func OpenSiteContentImage(id string) (*os.File, string, error) {
	if !siteImageIDPattern.MatchString(id) {
		return nil, "", os.ErrNotExist
	}
	root, err := os.OpenRoot(siteContentImagesDir())
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(id)
	if err != nil {
		return nil, "", err
	}
	contentType := map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}[path.Ext(id)]
	return f, contentType, nil
}
