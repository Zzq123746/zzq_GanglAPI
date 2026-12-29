package service

import (
	"context"
	"errors"
)

// Freeze participation before any concurrent worker can update its account's
// state. A scheduled round can share a worker batch with unrelated spot checks.
func (b *qualityBatch) planGallery(art []qualityJob) {
	b.candidates = make(map[QualityKey]bool)
	counts := make(map[string]int)
	for _, job := range art {
		k := job.key
		run, manual := b.queued[k]
		prev := b.get(k)
		fp := b.get(QualityKey{k.Account, k.Model, qualityFP})
		if manual {
			if run == "" {
				continue
			}
		} else if job.interval == 0 || fp.Blocked || fp.Verdict == "mismatch" || prev.Blocked || prev.Reduced ||
			prev.Verdict != "" && (prev.Verdict != "graded" || prev.Score < 60) {
			// Recovery checks, failed attempts and waiting-for-grader retries
			// have their own deadlines unrelated to the regular cadence.
			continue
		}
		if !b.candidates[k] {
			b.candidates[k] = true
			counts[k.Model]++
		}
	}
	for k := range b.candidates {
		if counts[k.Model] < 2 {
			delete(b.candidates, k)
		}
	}
}

// Called only after the worker barrier. A failed or cancelled round leaves
// its works private. Serialize with settings changes and admin publication.
func (b *qualityBatch) finishGallery(ctx context.Context, art []qualityJob) error {
	tx, err := b.s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	var revision int64
	if err = tx.QueryRowContext(ctx, "SELECT revision FROM quality_config WHERE id=1 FOR UPDATE").Scan(&revision); err != nil {
		return err
	}
	if revision != b.Revision {
		return errors.New("检测配置已更改，未发布旧批次")
	}
	var completed int
	if err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT (account_id,model)) FROM quality_results WHERE batch=$1 AND kind='pelican'`, b.id).Scan(&completed); err != nil {
		return err
	}
	if completed != len(art) {
		return errors.New("鹈鹕检测尚未全部完成，未发布")
	}

	// Previously queued accounts that are still unavailable may run later,
	// but they must not open a second public round for the same click.
	runs := make(map[string]bool)
	for _, job := range art {
		if run := b.queued[job.key]; run != "" && !runs[run] {
			if _, err = tx.ExecContext(ctx, "UPDATE quality_queue SET full_run='' WHERE full_run=$1", run); err != nil {
				return err
			}
			runs[run] = true
		}
	}

	// This one statement publishes all models together. On ties keep the
	// first completed work. Only pending rows can change, including on replay.
	_, err = tx.ExecContext(ctx, `WITH winners AS (
 SELECT DISTINCT ON (w.model) w.id
 FROM quality_works w JOIN quality_results r USING(id)
 WHERE w.batch=$1 AND w.selection='pending' AND w.expires_at>now()
 AND r.data->>'Verdict'='graded' AND (r.data->>'Score')::int>=60 AND octet_length(w.video)>0
 ORDER BY w.model,(r.data->>'Score')::int DESC,w.id
 )
 UPDATE quality_works SET published=id IN (SELECT id FROM winners),
 selection=CASE WHEN id IN (SELECT id FROM winners) THEN 'winner' ELSE 'other' END
 WHERE batch=$1 AND selection='pending'`, b.id)
	if err != nil {
		return err
	}
	return tx.Commit()
}
