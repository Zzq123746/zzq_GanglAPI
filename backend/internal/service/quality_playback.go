package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

// Only pre-upgrade clips need this worker. Never run the renderer from an
// HTTP request. Use one local render at a time across all replicas.
func (s *QualityService) repairGallery(ctx context.Context) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if hostResources.pauseQuality(qualityArt) {
			timer.Reset(time.Minute)
			continue
		}
		var pending bool
		err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT FROM quality_works WHERE NOT native_playback AND expires_at>now())").Scan(&pending)
		if err == nil && !pending {
			return
		}
		if err == nil {
			err = s.repairPublished(ctx, func(ctx context.Context, w *qualityWork) error { return qualityRender(ctx, w, nil) })
		}
		if err != nil && ctx.Err() == nil && !errors.Is(err, ErrQualityGalleryDisabled) {
			slog.Warn("quality playback repair deferred", "error", err)
		}
		delay := time.Minute
		if err != nil && !errors.Is(err, ErrQualityGalleryDisabled) {
			delay = 30 * time.Minute
		}
		timer.Reset(delay)
	}
}

type qualityRenderer func(context.Context, *qualityWork) error

func (s *QualityService) repairPublished(ctx context.Context, render qualityRenderer) error {
	rows, err := s.Gallery(ctx)
	if err != nil {
		return err
	}
	var firstError error
	// Process the newest clip of each model first.
	for i := range 10 {
		for _, row := range rows {
			if i >= len(row.Works) || row.Works[i].NativePlayback {
				continue
			}
			if hostResources.pauseQuality(qualityArt) {
				return nil
			}
			if !s.galleryEnabled(ctx) {
				return ErrQualityGalleryDisabled
			}
			id := row.Works[i].ID
			if err = s.repairClip(ctx, id, render); err != nil && ctx.Err() == nil {
				slog.Warn("quality clip unchanged", "id", id, "error", err)
				if firstError == nil {
					firstError = err
				}
			}
		}
	}
	return firstError
}

func (s *QualityService) repairClip(ctx context.Context, id int64, render qualityRenderer) error {
	release, acquired, err := tryAcquireDBAdvisoryLockWithError(ctx, s.db, hashAdvisoryLockID("gangl:quality:playback"))
	if err != nil || !acquired {
		return err
	}
	defer release()
	const eligible = "id=$1 AND NOT native_playback AND expires_at>now() AND " + publicQualityWork
	var w qualityWork
	var model, version string
	err = s.db.QueryRowContext(ctx, `SELECT html,model,(SELECT data->>'Version' FROM quality_results WHERE id=$1) FROM quality_works WHERE `+eligible, id).Scan(&w.html, &model, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return err
	}
	m, ok := cfg.Config.model(model)
	if !ok || !m.Public {
		return nil
	}
	if m.Prompt == "" {
		m.Prompt = cfg.Config.Prompt
	}
	// r106 already fixed new recordings but did not store a playback marker.
	if version == qualityArtVersion(m.Prompt, m.Effort) {
		_, err = s.db.ExecContext(ctx, "UPDATE quality_works SET native_playback=true WHERE "+eligible, id)
		return err
	}
	if err = render(ctx, &w); err != nil {
		return err
	}
	if !s.galleryEnabled(ctx) || len(w.video) == 0 || len(w.poster) == 0 {
		return nil
	}
	// Recheck visibility and expiry after rendering. Preserve the original
	// HTML, scores, scheduling decisions, publication and retention deadline.
	_, err = s.db.ExecContext(ctx, "UPDATE quality_works SET video=$2,poster=$3,native_playback=true WHERE "+eligible, id, w.video, w.poster)
	return err
}
