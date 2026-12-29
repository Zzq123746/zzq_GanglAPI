package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Keep output formatting separate from the rubric and its historical baseline.
const qualityGradeFormat = "只输出 JSON，不要代码围栏或额外说明。Parts 必须是按上述顺序排列的 8 个整数，Reason 和 Evidence 必须各为一个非空中文字符串，分别不超过 200 字。不要输出总分。确实无法判读时只返回 {}。"

var errQualityAbstained = errors.New("评分账号返回空对象，无法判读画面")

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
	limits := [...]int{10, 15, 15, 15, 20, 10, 10, 5}
	var values []json.RawMessage
	if json.Unmarshal(fields["parts"], &values) != nil || len(values) != len(limits) {
		return errors.New("评分明细 Parts 必须包含 8 项分数")
	}
	parts := make([]int, len(limits))
	score := 0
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
		score += v
	}
	reason, evidence := qualityGradeText(fields["reason"]), qualityGradeText(fields["evidence"])
	switch {
	case reason == "":
		return errors.New("缺少有效的评分理由 Reason")
	case evidence == "":
		return errors.New("缺少有效的关键帧证据 Evidence")
	case len(reason)+len(evidence) > 3000:
		return errors.New("评分理由和关键帧证据过长")
	case strings.ContainsRune(reason, 0) || strings.ContainsRune(evidence, 0):
		return errors.New("评分文本含无效字符")
	}
	r.Verdict, r.Parts, r.Score = "graded", parts, score
	r.Reason, r.Evidence = reason, evidence
	return nil
}
