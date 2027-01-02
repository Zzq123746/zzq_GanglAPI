package service

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Keep output formatting separate from the rubric and its historical baseline.
const qualityGradeFormat = `只输出一个 JSON 对象，不要围栏、总分或额外说明。Parts 为上述顺序的八项整数分，不得超过各项满分。Checks 为同序八个对象，每项包含 Name（照抄项目名，不含序号及满分）、Frames（1 至 18 的帧号数组）、Finding（具体发现和扣分原因，最多120字）。动作项4、5、6、8和严重缺陷至少列出两个不同帧号。仅整项失效时附加 "Critical":true。
仅第2项自行车结构的对象内必填 Chain 数组，对最后一张特写的四个帧号各写一个对象。每个对象包含 Frame（图中标注的采样帧号整数）、State（只能选 connected 连通、missing 缺失、broken 断开、unclear 看不清之一）、Finding（80字内说明前牙盘至后轮的可见路径、缺口或遮挡位置）。按帧独立观察，不得用整体印象补全细节。
仅第7项画面美观及细节的对象内必填 Road 数组，固定三个对象，从全图第1–6、7–12、13–18帧各选一帧。每个对象包含 Frame（采样帧号整数）、State（仅用 centered 居中、off_center 明显偏离、no_road 无道路、unclear 看不清）、Finding（80字内说明道路边界与车轮落点关系，或无道路、看不清的依据）。无道路也填写三段。
Reason 写简短中文总结，Evidence 写关键帧变化，分别不超过200字。无法判读整份作品时只返回 {}。`

var errQualityAbstained = errors.New("评分账号返回空对象，无法判读画面")

var qualityCheckNames = [...]string{"鹈鹕形态及身体结构", "自行车结构", "骑行姿势", "双脚与踏板联动", "车轮旋转及协调", "动画流畅性", "画面美观及细节", "整体完成度"}
var qualityCheckMaxima = [...]int{15, 15, 15, 20, 10, 10, 10, 5}

// Accept a single object surrounded by prose or a Markdown fence. Never
// select a score from multiple objects, arrays or conflicting field names.
func qualityGradeFields(raw string) (map[string]json.RawMessage, error) {
	start, end := strings.IndexByte(raw, '{'), strings.LastIndexByte(raw, '}')
	if start < 0 || end < start || strings.ContainsAny(raw[:start], "[]}") || strings.ContainsAny(raw[end+1:], "[]{") {
		return nil, errors.New("评分回复缺少独立的 JSON 对象")
	}
	object := raw[start : end+1]
	if !json.Valid([]byte(object)) {
		return nil, errors.New("评分回复包含多个对象或 JSON 不完整")
	}
	d := json.NewDecoder(strings.NewReader(object))
	if _, err := d.Token(); err != nil {
		return nil, errors.New("无法读取评分对象")
	}
	fields := make(map[string]json.RawMessage, 3)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok {
			return nil, errors.New("无法读取评分字段")
		}
		name = strings.ToLower(name)
		if _, duplicate := fields[name]; duplicate {
			return nil, errors.New("评分回复含重复字段")
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, errors.New("无法读取评分内容")
		}
		fields[name] = value
	}
	if len(fields) == 0 {
		return nil, errQualityAbstained
	}
	return fields, nil
}

func qualityGradeText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var lines []string
	if json.Unmarshal(raw, &lines) != nil {
		return ""
	}
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
		if lines[i] == "" {
			return ""
		}
	}
	return strings.Join(lines, "，")
}

func qualityParseGrade(raw string, r *QualityResult) error {
	fields, err := qualityGradeFields(raw)
	if err != nil {
		return err
	}
	limits := qualityCheckMaxima
	var values []json.RawMessage
	if json.Unmarshal(fields["parts"], &values) != nil || len(values) != len(limits) {
		return errors.New("评分明细 Parts 必须包含 8 项分数")
	}
	parts := make([]int, len(limits))
	for i, limit := range limits {
		// Accept 9, "9" and 9.0, without rounding fractional scores.
		var n json.Number
		if err := json.Unmarshal(values[i], &n); err != nil {
			return fmt.Errorf("第 %d 项分数应为整数", i+1)
		}
		whole, fraction, _ := strings.Cut(n.String(), ".")
		v, err := strconv.Atoi(whole)
		if err != nil || strings.Trim(fraction, "0") != "" || v < 0 || v > limit {
			return fmt.Errorf("第 %d 项分数应为 0 到 %d 的整数", i+1, limit)
		}
		parts[i] = v
	}
	checks, err := qualityChecks(fields["checks"], parts)
	if err != nil {
		return err
	}
	reason, evidence := qualityGradeText(fields["reason"]), qualityGradeText(fields["evidence"])
	switch {
	case reason == "":
		return errors.New("缺少有效的评分理由 Reason")
	case evidence == "":
		return errors.New("缺少有效的关键帧证据 Evidence")
	case utf8.RuneCountInString(reason) > 200 || utf8.RuneCountInString(evidence) > 200:
		return errors.New("评分理由和关键帧证据过长")
	case strings.ContainsRune(reason, 0) || strings.ContainsRune(evidence, 0):
		return errors.New("评分文本含无效字符")
	}
	r.Verdict, r.Parts, r.Checks = "graded", parts, checks
	r.Reason, r.Evidence = reason, evidence
	r.Score, r.ScoreLimit = qualityTotal(r)
	if r.Static {
		r.Reason = "整段录制画面静止，踩踏、车轮运动、流畅性及整体完成度均计零分。"
		r.Evidence = "系统逐帧核对了 108 帧录制画面，所有帧均与首帧相同。"
	}
	return nil
}

func qualityChecks(raw json.RawMessage, parts []int) ([]QualityCheck, error) {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) != len(qualityCheckNames) {
		return nil, errors.New("评分明细 Checks 必须包含 8 项细节证据")
	}
	checks := make([]QualityCheck, len(items))
	for i, item := range items {
		c := &checks[i]
		// Scores are declared just once in Parts. If the judge repeats a
		// score or maximum inside a check it must agree with the rubric.
		fields, err := qualityGradeFields(string(item))
		if err != nil {
			return nil, fmt.Errorf("第 %d 项证据对象无效或含重复字段", i+1)
		}
		if json.Unmarshal(item, c) != nil || strings.TrimSpace(c.Name) != qualityCheckNames[i] {
			return nil, fmt.Errorf("第 %d 项证据格式有误，Name 应为%s", i+1, qualityCheckNames[i])
		}
		if (fields["score"] != nil && (c.Score != parts[i] || string(fields["score"]) == "null")) ||
			(fields["max"] != nil && c.Max != qualityCheckMaxima[i]) {
			return nil, fmt.Errorf("第 %d 项分数或满分不一致", i+1)
		}
		c.Name, c.Score, c.Max = qualityCheckNames[i], parts[i], qualityCheckMaxima[i]
		c.Finding = strings.TrimSpace(c.Finding)
		if c.Finding == "" || utf8.RuneCountInString(c.Finding) > 120 || strings.ContainsRune(c.Finding, 0) {
			return nil, fmt.Errorf("第 %d 项 Finding 应为 1 到 120 字的具体发现", i+1)
		}
		if len(c.Frames) == 0 || len(c.Frames) > len(qualityFrameIndices) {
			return nil, fmt.Errorf("第 %d 项缺少有效帧号", i+1)
		}
		slices.Sort(c.Frames)
		if c.Frames[0] < 1 || c.Frames[len(c.Frames)-1] > len(qualityFrameIndices) {
			return nil, fmt.Errorf("第 %d 项帧号应为 1 到 18", i+1)
		}
		c.Frames = slices.Compact(c.Frames)
		if (c.Critical || (i >= 3 && i <= 5) || i == 7) && len(c.Frames) < 2 {
			return nil, fmt.Errorf("第 %d 项需要至少两个不同帧号", i+1)
		}
		if c.Critical && c.Score != 0 {
			return nil, fmt.Errorf("第 %d 项标记整项失效却未给零分", i+1)
		}
		if i == 1 {
			if err := qualityValidateChain(fields["chain"], c.Chain); err != nil {
				return nil, err
			}
		} else if fields["chain"] != nil {
			return nil, errors.New("仅第 2 项自行车结构应填写 Chain")
		}
		if i == 6 {
			if err := qualityValidateRoad(fields["road"], c.Road); err != nil {
				return nil, err
			}
		} else if fields["road"] != nil {
			return nil, errors.New("仅第 7 项画面美观及细节应填写 Road")
		}
	}
	return checks, nil
}

func qualityValidateChain(raw json.RawMessage, chain []QualityFrameObservation) error {
	if len(chain) != len(qualityChainFrames) {
		return fmt.Errorf("第 2 项缺少链条证据，Chain 必须逐一包含采样帧 %v", qualityChainFrames)
	}
	if err := qualityValidateObservations(raw, chain, "链条", "connected", "missing", "broken", "unclear"); err != nil {
		return err
	}
	for i, f := range chain {
		if f.Frame != qualityChainFrames[i] {
			return fmt.Errorf("链条证据 Chain 帧号必须为 %v 且不能重复", qualityChainFrames)
		}
	}
	return nil
}

func qualityValidateRoad(raw json.RawMessage, road []QualityFrameObservation) error {
	if len(road) != 3 {
		return errors.New("第 7 项缺少骑行位置证据，Road 必须包含前、中、后三段各一帧")
	}
	if err := qualityValidateObservations(raw, road, "骑行位置", "centered", "off_center", "no_road", "unclear"); err != nil {
		return err
	}
	// Separate time windows keep neighbouring frames of a brief wobble from
	// supplying all the evidence for a sustained offset.
	for i, f := range road {
		if f.Frame < i*6+1 || f.Frame > (i+1)*6 {
			return errors.New("骑行位置 Road 帧号必须从 1–6、7–12、13–18 各选一帧")
		}
	}
	return nil
}

func qualityValidateObservations(raw json.RawMessage, frames []QualityFrameObservation, label string, allowed ...string) error {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil || len(items) != len(frames) {
		return fmt.Errorf("%s证据格式无效", label)
	}
	for i, item := range items {
		if _, err := qualityGradeFields(string(item)); err != nil {
			return fmt.Errorf("%s证据格式无效或含重复字段", label)
		}
		f := &frames[i]
		f.State = strings.ToLower(strings.TrimSpace(f.State))
		if !slices.Contains(allowed, f.State) {
			return fmt.Errorf("%s State 必须为 %s", label, strings.Join(allowed, "、"))
		}
		f.Finding = strings.TrimSpace(f.Finding)
		if f.Finding == "" || utf8.RuneCountInString(f.Finding) > 80 || strings.ContainsRune(f.Finding, 0) {
			return fmt.Errorf("%s Finding 应为 1 到 80 字的具体发现", label)
		}
	}
	slices.SortFunc(frames, func(a, b QualityFrameObservation) int { return cmp.Compare(a.Frame, b.Frame) })
	return nil
}

// Only a confirmed failure limits the rating. Missing data never counts as
// a zero. Preserve the part breakdown and expose the applied cap to admins.
func qualityTotal(r *QualityResult) (int, int) {
	total, limit := 0, 100
	offset := 0
	for _, f := range r.Checks[6].Road {
		if f.State == "off_center" {
			offset++
		}
	}
	if offset >= 2 {
		limit = 89
		r.Reason = fmt.Sprintf("%d 段画面显示自行车明显偏离道路中部。", offset) + r.Reason
	}
	bike := &r.Checks[1]
	defects := 0
	for _, f := range bike.Chain {
		if f.State == "missing" || f.State == "broken" {
			defects++
		}
	}
	if defects >= 2 {
		// Preserve credit for the rest of the bicycle, never raise a lower grade.
		bike.Score = min(bike.Score, 8)
		r.Parts[1] = bike.Score
		limit = 79
		r.Reason = fmt.Sprintf("%d 帧显示链条缺失或断开，自行车结构最高计 8 分。", defects) + r.Reason
	}
	for i := range r.Checks {
		c := &r.Checks[i]
		if r.Static && (i == 3 || i == 4 || i == 5 || i == 7) {
			c.Critical, c.Score, r.Parts[i] = true, 0, 0
			c.Frames = []int{1, 18}
			c.Finding = "系统逐帧核对，全部 108 帧完全相同，未发生运动。"
		}
		if c.Critical {
			limit = 79
			if i == 7 {
				limit = 39
			}
		}
		total += c.Score
	}
	if limit < 100 {
		return min(total, limit), limit
	}
	return total, 0
}
