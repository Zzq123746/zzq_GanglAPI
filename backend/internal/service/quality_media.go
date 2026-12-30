package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

var qualityGrades = []string{"excellent", "average", "broken"}

func qualitySample(ctx context.Context, path string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	// Restrict demuxing to local videos. No playlists or external resources.
	probe := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-show_entries", "format=duration", "-of", "csv=p=0", path)
	probe.Env = []string{"PATH=" + os.Getenv("PATH")}
	raw, err := probe.Output()
	if err != nil {
		return nil, errors.New("视频解析失败")
	}
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
	if err != nil || !(seconds >= 1 && seconds <= 60) {
		return nil, errors.New("视频时长需为 1 至 60 秒")
	}
	filter := fmt.Sprintf("fps=%.8f,scale=420:280:force_original_aspect_ratio=decrease,pad=420:280:(ow-iw)/2:(oh-ih)/2,tile=4x3:padding=3", 12.0/seconds)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-v", "error", "-threads", "1", "-protocol_whitelist", "file", "-f", "mov", "-i", path, "-an", "-vf", filter, "-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg", "-q:v", "3", "-")
	cmd.Env = probe.Env
	sheet, err := cmd.Output()
	if err != nil || len(sheet) == 0 {
		return nil, errors.New("视频抽帧失败")
	}
	return sheet, nil
}
func qualityHTML(text string) []byte {
	text = strings.TrimSpace(text)
	if i := strings.Index(text, "```"); i >= 0 {
		tail := text[i+3:]
		if j := strings.IndexByte(tail, '\n'); j >= 0 {
			if k := strings.LastIndex(tail, "```"); k > j {
				text = tail[j+1 : k]
			}
		}
	}
	return []byte(text)
}
func qualityRender(ctx context.Context, w *qualityWork, views *qualityViews) error {
	dir, err := os.MkdirTemp("", "gangl-pelican-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	script, err := filepath.Abs("resources/pelican/render.cjs")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", script)
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "TMPDIR=" + dir, "PATH=" + os.Getenv("PATH"), "LANG=C.UTF-8"}
	if views != nil {
		cmd.Env = append(cmd.Env, "QUALITY_SAMPLES="+qualitySampleIndices())
	}
	cmd.Stdin = bytes.NewReader(w.html)
	if err = cmd.Run(); err != nil {
		return errors.New("隔离渲染失败")
	}
	path := filepath.Join(dir, "clip.mp4")
	if info, e := os.Stat(path); e != nil || info.Size() > 16<<20 {
		return errors.New("视频不可用或过大")
	}
	if w.video, err = os.ReadFile(path); err != nil {
		return err
	}
	if w.poster, err = os.ReadFile(filepath.Join(dir, "poster.jpg")); err != nil {
		return err
	}
	if views == nil {
		return nil
	}
	return views.build(ctx, dir)
}

type QualityTemplate struct {
	ID           int64
	Grade, Title string
}

func qualityOriginal(grade string) string { return "resources/pelican/" + grade + ".mp4" }
func (s *QualityService) AddTemplate(ctx context.Context, v QualityTemplate, video []byte) error {
	if !slices.Contains(qualityGrades, v.Grade) || len(v.Title) > 150 || len(video) > 24<<20 || len(video) < 12 || string(video[4:8]) != "ftyp" {
		return errors.New("请上传 24 MB 以内的 MP4 模板")
	}
	f, err := os.CreateTemp("", "gangl-template-*.mp4")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(video)
	_ = f.Close()
	if err != nil {
		return err
	}
	sheet, err := qualitySample(ctx, f.Name())
	if err != nil {
		return err
	}
	if v.ID > 0 {
		res, e := s.db.ExecContext(ctx, "UPDATE quality_templates SET grade=$1,title=$2,video=$3,sheet=$4 WHERE id=$5", v.Grade, v.Title, video, sheet, v.ID)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("模板不存在")
		}
		return nil
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO quality_templates(grade,title,video,sheet) VALUES($1,$2,$3,$4)", v.Grade, v.Title, video, sheet)
	return err
}

const publicQualityWork = `published AND id IN (SELECT x.id FROM quality_eligible_works x WHERE x.model=quality_works.model AND x.published AND x.expires_at>now() ORDER BY x.expires_at DESC, x.id DESC LIMIT 10) AND EXISTS(SELECT FROM quality_config, jsonb_array_elements(config->'Models') m WHERE m->>'Model'=model AND m->>'Public'='true')`

func (s *QualityService) Media(ctx context.Context, id int64, kind string, admin bool) ([]byte, string, error) {
	if !admin && !s.galleryEnabled(ctx) {
		return nil, "", ErrQualityGalleryDisabled
	}
	var data []byte
	if admin && kind == "template" {
		if id < 0 && id >= -3 {
			raw, err := os.ReadFile(qualityOriginal(qualityGrades[-id-1]))
			return raw, "video/mp4", err
		}
		err := s.db.QueryRowContext(ctx, "SELECT video FROM quality_templates WHERE id=$1", id).Scan(&data)
		return data, "video/mp4", err
	}
	typ, ok := map[string]string{"poster": "image/jpeg", "video": "video/mp4", "html": "application/octet-stream"}[kind]
	if !ok || !admin && kind == "html" {
		return nil, "", io.EOF
	}
	// Both the gallery and downloads enforce the same visibility and retention window.
	query := "SELECT " + kind + " FROM quality_works WHERE id=$1 AND expires_at>now()"
	if !admin {
		query += " AND " + publicQualityWork
	}
	err := s.db.QueryRowContext(ctx, query, id).Scan(&data)
	return data, typ, err
}
