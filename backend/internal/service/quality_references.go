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
	// Always include the three anchors and sample one upload per tier. Fetch only the
	// selected sheets, never all MP4 blobs. Use a single statement snapshot.
	rows, err := s.db.QueryContext(ctx, `WITH pool AS (
      SELECT id,grade,title FROM quality_templates WHERE octet_length(sheet)>0
      UNION ALL VALUES (-1,'excellent','原始基准'),(-2,'average','原始基准'),(-3,'broken','原始基准')
    ), picked AS (
      SELECT *,row_number() OVER (PARTITION BY grade ORDER BY (id < 0) DESC,random()) AS n FROM pool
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

func qualityGradingInput(r *QualityResult, sheets [][]byte, refs []qualityReference) qualityInput {
	var labels strings.Builder
	images := make([][]byte, 0, len(refs)+len(sheets))
	r.References = nil
	for i, ref := range refs {
		name := map[string]string{"excellent": "优秀", "average": "一般", "broken": "明显错误"}[ref.Grade]
		fmt.Fprintf(&labels, "图%d为%s参考（12帧）。", i+1, name)
		r.References = append(r.References, ref.QualityTemplate)
		images = append(images, ref.Sheet)
	}
	start := len(images) + 1
	fmt.Fprintf(&labels, "图%d至%d是同一份待评动画的整体、上方身体区、下方车轮车架区、中下方脚踏区，每图18帧。图%d为同一动画的传动区域原尺寸特写，按顺序为采样帧%v。同号同一时刻。只对这最后五张图评分，证据只能引用待评帧号。严格比较结构、动作与完成度，允许介于各档之间，画风、配色、构图和装饰不同不扣分。", start, start+len(qualityRegions)-1, start+len(qualityRegions), qualityChainFrames)
	if r.Static {
		_, _ = labels.WriteString("录制的108帧逐帧完全相同，运动与整体完成度为零，请据实描述。")
	}
	return qualityInput{Text: qualityScale + labels.String() + qualityMark + qualityGradeFormat, Images: append(images, sheets...)}
}
