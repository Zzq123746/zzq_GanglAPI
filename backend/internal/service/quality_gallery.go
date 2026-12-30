package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// A scheduled work belongs to the start of its configured period, regardless
// of poll time, fingerprint completion time, worker order or manual reruns.
type qualityTarget struct {
	Account  int64
	Model    string
	Interval int
	Due      time.Time
}
type qualityCycle struct {
	ID, Slot, Origin string
	Opened           time.Time
	Targets          []qualityTarget
}

func qualitySlot(now time.Time, minutes int) time.Time {
	step := int64(minutes) * 60
	return time.Unix(now.Unix()/step*step, 0).UTC()
}

func (b *qualityBatch) plans(now time.Time) []qualityCycle {
	bySlot := map[string]int{}
	var plans []qualityCycle
	for i := range b.accounts {
		a := &b.accounts[i]
		rule := b.Config.rule(a)
		if rule.Disabled || a.IsCredentialShadow() || (!a.IsOpenAIOAuthLike() && !a.IsOpenAIApiKey()) {
			continue
		}
		for _, m := range b.Config.Models {
			if (len(rule.Models) > 0 && !slices.Contains(rule.Models, m.Model)) || !a.IsModelSupported(m.Model) {
				continue
			}
			k := QualityKey{a.ID, m.Model, qualityArt}
			ticket, manual := b.queued[k]
			slot, origin := "", "scheduled"
			target := qualityTarget{a.ID, m.Model, rule.Pelican, now}
			switch {
			case manual && ticket != "":
				origin, slot = "all", "all/"+ticket
			case manual:
				origin, slot = "spot", "spot/"+b.id
			case rule.Pelican > 0:
				start := qualitySlot(now, rule.Pelican)
				last := b.states[k]
				if !last.Created.Before(start) {
					continue
				}
				// Include late targets in the roster even before they can
				// run. A legacy off-boundary deadline cannot split the round.
				if last.Next.After(start) && last.Next.Before(start.Add(time.Duration(rule.Pelican)*time.Minute)) {
					target.Due = last.Next
				} else {
					target.Due = start
				}
				slot = fmt.Sprintf("period/%d", start.Unix())
			default:
				continue
			}
			idx, ok := bySlot[slot]
			if !ok {
				idx = len(plans)
				bySlot[slot] = idx
				plans = append(plans, qualityCycle{Slot: slot, Origin: origin, Opened: now})
			}
			plans[idx].Targets = append(plans[idx].Targets, target)
		}
	}
	slices.SortStableFunc(plans, func(a, c qualityCycle) int {
		return strings.Compare(a.Origin, c.Origin)
	})
	return plans
}

// One animation leader claims the manual tickets and freezes the roster in
// the same transaction. New requests cannot get consumed by an older cycle.
func (b *qualityBatch) nextCycle(ctx context.Context) (*qualityCycle, error) {
	tx, err := b.s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	var rev int64
	if err = tx.QueryRowContext(ctx, "SELECT revision FROM quality_config WHERE id=1 FOR UPDATE").Scan(&rev); err != nil {
		return nil, err
	}
	if rev != b.Revision {
		return nil, nil
	}
	var cycle qualityCycle
	var raw []byte
	err = tx.QueryRowContext(ctx, `SELECT id,slot,origin,opened_at,roster FROM quality_cycles
 WHERE revision=$1 AND closed_at IS NULL ORDER BY opened_at LIMIT 1`, rev).Scan(&cycle.ID, &cycle.Slot, &cycle.Origin, &cycle.Opened, &raw)
	if err == nil {
		if err = json.Unmarshal(raw, &cycle.Targets); err != nil {
			return nil, err
		}
		return &cycle, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	for _, p := range b.plans(time.Now().UTC()) {
		p.ID = b.id
		raw, err = json.Marshal(p.Targets)
		if err != nil {
			return nil, err
		}
		res, e := tx.ExecContext(ctx, `INSERT INTO quality_cycles(id,slot,origin,revision,roster,opened_at)
 VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(slot) DO NOTHING`, p.ID, p.Slot, p.Origin, rev, string(raw), p.Opened)
		if e != nil {
			return nil, e
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue
		}
		if p.Origin != "scheduled" {
			for _, v := range p.Targets {
				k := QualityKey{v.Account, v.Model, qualityArt}
				res, e = tx.ExecContext(ctx, `DELETE FROM quality_queue WHERE kind='pelican' AND account_id=$1 AND model=$2 AND full_run=$3`, v.Account, v.Model, b.queued[k])
				if e != nil {
					return nil, e
				}
				if n, _ := res.RowsAffected(); n != 1 {
					return nil, nil
				}
			}
		}
		return &p, tx.Commit()
	}
	return nil, nil
}

func (b *qualityBatch) cycleJobs(ctx context.Context, c *qualityCycle, fp []qualityJob) ([]qualityJob, bool, error) {
	b.id = c.ID
	rows, err := b.s.db.QueryContext(ctx, "SELECT account_id,model FROM quality_results WHERE batch=$1 AND kind='pelican'", b.id)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = rows.Close() }()
	done := map[QualityKey]bool{}
	for rows.Next() {
		k := QualityKey{Kind: qualityArt}
		if err = rows.Scan(&k.Account, &k.Model); err != nil {
			return nil, false, err
		}
		done[k] = true
	}
	if err = rows.Err(); err != nil {
		return nil, false, err
	}
	accounts := map[int64]*Account{}
	for i := range b.accounts {
		accounts[b.accounts[i].ID] = &b.accounts[i]
	}
	pending := map[QualityKey]bool{}
	for _, j := range fp {
		_, forced := b.queued[j.key]
		pending[j.key] = forced || !b.states[j.key].Next.After(c.Opened)
	}
	counts := map[string]int{}
	for _, t := range c.Targets {
		counts[t.Model]++
	}
	b.candidates = make(map[QualityKey]bool)
	var jobs []qualityJob
	waiting := false
	now := time.Now()
	for _, t := range c.Targets {
		k := QualityKey{t.Account, t.Model, qualityArt}
		if done[k] {
			continue
		}
		a := accounts[t.Account]
		model, _ := b.Config.model(t.Model)
		if c.Origin != "spot" && counts[k.Model] > 1 {
			b.candidates[k] = true
		}
		if t.Due.After(now) {
			waiting = true
			continue
		}
		if a == nil {
			// The account disappeared while its cycle was active. Preserve
			// the history entry without recreating a deleted state row.
			if _, err = b.s.db.ExecContext(ctx, `INSERT INTO quality_results(batch,account_id,model,kind,data)
            SELECT $1,$2,$3,'pelican',jsonb_build_object('Account',$2::bigint,'Model',$3::text,'Batch',$1::text,'Kind','pelican','Created',now(),'Verdict','skipped','Reason','账号已删除')
            FROM quality_config WHERE revision=$4`, b.id, t.Account, t.Model, b.Revision); err != nil {
				return nil, false, err
			}
			continue
		}
		if pending[QualityKey{t.Account, t.Model, qualityFP}] {
			// Wait for the fingerprint phase for this cycle, never for a
			// chain of unrelated retries. Skipped members do not vote.
			return nil, true, nil
		}
		jobs = append(jobs, qualityJob{a: a, key: k, model: model, interval: t.Interval, due: t.Due})
	}
	return jobs, waiting, nil
}

func (b *qualityBatch) finishGallery(ctx context.Context, c *qualityCycle) error {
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
		return errors.New("配置已更改，未发布旧批次")
	}
	// Match each planned pair, not just a count. A spot test cannot
	// substitute for an unfinished participant even with the same model.
	res, err := tx.ExecContext(ctx, `UPDATE quality_cycles c SET closed_at=now(),sheets=NULL
 WHERE c.id=$1 AND c.closed_at IS NULL AND c.revision=$2 AND NOT EXISTS (
 SELECT FROM jsonb_array_elements(c.roster) t WHERE NOT EXISTS (
 SELECT FROM quality_results r WHERE r.batch=c.id AND r.kind='pelican'
 AND r.account_id=(t->>'Account')::bigint AND r.model=t->>'Model'))`, c.ID, revision)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.New("本轮尚未全部完成或已结束")
	}
	_, err = tx.ExecContext(ctx, `WITH winners AS (
 SELECT DISTINCT ON (v.model) v.id FROM quality_eligible_works v JOIN quality_works w USING(id)
 WHERE v.batch=$1 AND w.selection='pending'
 ORDER BY v.model,v.score DESC,v.id
 )
 UPDATE quality_works SET published=id IN (SELECT id FROM winners),
 selection=CASE WHEN id IN (SELECT id FROM winners) THEN 'winner' ELSE 'other' END
 WHERE batch=$1 AND selection='pending'`, c.ID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func cancelQualityCycles(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `WITH stopped AS (
        UPDATE quality_cycles SET closed_at=now(),sheets=NULL WHERE closed_at IS NULL RETURNING id
    ) UPDATE quality_works SET selection='cancelled' WHERE selection='pending' AND batch IN (SELECT id FROM stopped)`)
	return err
}
