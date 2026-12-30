package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
)

// The same ordered sheets are attached to every initial and retry request
// within the cycle. Titles are admin metadata only, never grader instructions.
type qualityReference struct {
	QualityTemplate
	Sheet []byte
}

func (s *QualityService) sampleReferences(ctx context.Context) ([]qualityReference, error) {
	// Choose uniformly from uploaded and built-in examples. Fetch only the
	// selected sheets, never all MP4 blobs. Use a single statement snapshot.
	rows, err := s.db.QueryContext(ctx, `WITH pool AS (
      SELECT id,grade,title FROM quality_templates WHERE octet_length(sheet)>0
      UNION ALL VALUES (-1,'excellent','原始基准'),(-2,'average','原始基准'),(-3,'broken','原始基准')
    ), picked AS (
      SELECT *,row_number() OVER (PARTITION BY grade ORDER BY random()) AS n FROM pool
    )
    SELECT p.id,p.grade,p.title,t.sheet FROM picked p LEFT JOIN quality_templates t USING(id)
    WHERE p.n<=2 ORDER BY p.grade,p.n`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var refs []qualityReference
	for rows.Next() {
		var ref qualityReference
		if err = rows.Scan(&ref.ID, &ref.Grade, &ref.Title, &ref.Sheet); err != nil {
			return nil, err
		}
		refs = append(refs, ref)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for i, r := range refs {
		if r.ID >= 0 {
			continue
		}
		if len(s.originals[r.Grade]) == 0 {
			sheet, e := qualitySample(ctx, qualityOriginal(r.Grade))
			if e != nil {
				return nil, fmt.Errorf("原始参考作品抽帧失败 %s，%w", r.Grade, e)
			}
			if s.originals == nil {
				s.originals = map[string][]byte{}
			}
			s.originals[r.Grade] = sheet
		}
		refs[i].Sheet = s.originals[r.Grade]
	}
	rand.Shuffle(len(refs), func(i, j int) { refs[i], refs[j] = refs[j], refs[i] })
	return refs, nil
}

func (b *qualityBatch) loadReferences(ctx context.Context) error {
	var raw []byte
	err := b.s.db.QueryRowContext(ctx, "SELECT sheets FROM quality_cycles WHERE id=$1 AND closed_at IS NULL", b.id).Scan(&raw)
	if err != nil {
		return err
	}
	if len(raw) > 0 {
		return json.Unmarshal(raw, &b.refs)
	}
	refs, err := b.s.sampleReferences(ctx)
	if err != nil {
		return err
	}
	if len(refs) < 3 {
		return errors.New("缺少三档参考作品")
	}
	raw, err = json.Marshal(refs)
	if err != nil {
		return err
	}
	if _, err = b.s.db.ExecContext(ctx, "UPDATE quality_cycles SET sheets=$2 WHERE id=$1 AND closed_at IS NULL", b.id, raw); err != nil {
		return err
	}
	b.refs = refs
	return nil
}

func qualityGradingInput(r *QualityResult, sheet []byte, refs []qualityReference) qualityInput {
	var labels strings.Builder
	images := make([][]byte, 0, len(refs)+1)
	r.References = nil
	for i, ref := range refs {
		name := map[string]string{"excellent": "优秀", "average": "一般", "broken": "明显错误"}[ref.Grade]
		fmt.Fprintf(&labels, "图%d为%s参考。", i+1, name)
		r.References = append(r.References, ref.QualityTemplate)
		images = append(images, ref.Sheet)
	}
	fmt.Fprintf(&labels, "只评最后一张图%d。严格对照参考作品的结构、动作与完成度，分数可在各档之间过渡。画风、配色、构图、服饰和背景可以不同。不得因未模仿参考元素扣分。静止、仅背景移动、脚踏脱离和畸形结构必须据实扣分。请在理由中指出与参考的差异和主要扣分项。", len(images)+1)
	return qualityInput{Text: qualityScale + labels.String() + qualityMark + qualityGradeFormat, Images: append(images, sheet)}
}
