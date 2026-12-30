//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestQualityGradeFormats(t *testing.T) {
	for _, raw := range []string{
		qualitySampleGrade,
		"```json\n" + qualitySampleGrade + "\n```",
		"评分结果如下\n" + qualitySampleGrade + "\n以上为评分。",
		strings.NewReplacer(`"Parts":[13,14,`, `"parts":["13",14.0,`, `"Evidence":"第 1–4 帧双脚交替"`, `"evidence":["第 1–4 帧双脚交替","第 5 帧踏板转动"],"total":100`).Replace(qualitySampleGrade),
	} {
		var r QualityResult
		require.NoError(t, qualityParseGrade(raw, &r))
		require.Equal(t, "graded", r.Verdict)
		require.Equal(t, 85, r.Score)
		require.Contains(t, r.Evidence, "第 1–4 帧双脚交替")
	}
}

func TestQualityGradeRejectsAmbiguousOrMissingEvidence(t *testing.T) {
	for _, tc := range []struct{ raw, problem string }{
		{"{}", "无法判读"},
		{"not a grade", "JSON"},
		{strings.Replace(qualitySampleGrade, `"Checks"`, `"missing"`, 1), "8 项细节"},
		{strings.Replace(qualitySampleGrade, `"Score":13`, `"Score":9`, 1), "不一致"},
		{strings.Replace(qualitySampleGrade, `"Max":15`, `"Max":20`, 1), "不一致"},
		{strings.Replace(qualitySampleGrade, `"Name":`, `"Name":"A","name":`, 1), "重复"},
		{strings.Replace(qualitySampleGrade, `"车轮旋转及协调"`, `"自行车结构"`, 1), "第 5 项"},
		{strings.Replace(qualitySampleGrade, `[1,4]`, `[]`, 1), "帧号"},
		{strings.ReplaceAll(qualitySampleGrade, `[1,4]`, `[2,2]`), "两个不同帧号"},
		{strings.Replace(qualitySampleGrade, `[1,4]`, `[0,4]`, 1), "1 到 18"},
		{strings.Replace(qualitySampleGrade, `[1,4]`, `[1,19]`, 1), "1 到 18"},
		{strings.Replace(qualitySampleGrade, `[1,4]`, `[1,1.2]`, 1), "格式有误"},
		{strings.Replace(qualitySampleGrade, "嘴与头部相连，眼睛略有偏移", "  ", 1), "Finding"},
		{strings.Replace(qualitySampleGrade, "嘴与头部相连，眼睛略有偏移", `\u0000`, 1), "Finding"},
		{strings.Replace(qualitySampleGrade, "嘴与头部相连，眼睛略有偏移", strings.Repeat("字", 121), 1), "Finding"},
		{strings.Replace(qualitySampleGrade, `"Name":`, `"Critical":true,"Name":`, 1), "未给零分"},
		{qualitySampleGrade + qualitySampleGrade, "多个对象"},
		{"[" + qualitySampleGrade + "]", "独立"},
		{strings.Replace(qualitySampleGrade, `"Parts"`, `"parts":[],"Parts"`, 1), "重复"},
		{`{"Parts":[1,2,3]}`, "8 项"},
		{strings.Replace(qualitySampleGrade, "[13", "[null", 1), "第 1 项"},
		{strings.Replace(qualitySampleGrade, "[13", "[13.00000000000001", 1), "第 1 项"},
		{strings.Replace(qualitySampleGrade, ",16,", ",21,", 1), "第 4 项"},
		{strings.Replace(qualitySampleGrade, ",16,", ",-1,", 1), "第 4 项"},
		{strings.Replace(qualitySampleGrade, "姿势自然", " ", 1), "Reason"},
		{strings.Replace(qualitySampleGrade, "Evidence", "Comment", 1), "Evidence"},
		{strings.Replace(qualitySampleGrade, "姿势自然", strings.Repeat("字", 1001), 1), "过长"},
		{strings.Replace(qualitySampleGrade, "姿势自然", `\u0000`, 1), "无效字符"},
	} {
		r := QualityResult{Verdict: "error"}
		require.ErrorContains(t, qualityParseGrade(tc.raw, &r), tc.problem)
		require.Equal(t, QualityResult{Verdict: "error"}, r)
	}
}

func TestQualityGradeRetry(t *testing.T) {
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	first := QualityKey{69, "gpt-6.2-sol", qualityFP}
	key := QualityKey{112, first.Model, qualityArt}

	base := qualityGraders{{account: key.Account, models: []string{key.Model}}, {account: first.Account, models: []string{first.Model}}}
	all := append(base, qualityGrader{account: 127, models: []string{"gpt-6.3-astra"}})
	for _, tc := range []struct {
		name          string
		pool          qualityGraders
		first, second string
		wantIDs       []int64
		problem       string
	}{
		{"valid", all, qualitySampleGrade, "", []int64{69}, ""},
		{"alternate", all, `{"Parts":[9],"Reason":"private"}`, qualitySampleGrade, []int64{69, 127}, ""},
		{"abstention", all, "{}", qualitySampleGrade, []int64{69, 127}, ""},
		{"same judge corrects format", base, "private", qualitySampleGrade, []int64{69, 69}, ""},
		{"no other judge", base, "{}", "", []int64{69}, "无法判读"},
		{"two failures", all, "private", `{"Parts":[]}`, []int64{69, 127}, "8 项"},
		{"budget", all, "private", "budget", []int64{69, 127}, "当日预算"},
		{"first request blocked", all, "budget", "", []int64{69}, "当日预算"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := QualityResult{QualityKey: key, Verdict: "error", Created: time.Now()}
			var ids []int64
			err := tc.pool.score(context.Background(), first, &r, qualityTestSheets, func(_ context.Context, id int64, model string, input qualityInput) (string, error) {
				ids = append(ids, id)
				require.NotEqual(t, key.Account, id)
				require.Equal(t, qualityTestSheets, input.Images)
				require.Contains(t, input.Text, qualityGradeFormat)
				require.NotContains(t, input.Text, "private")
				require.Equal(t, r.JudgeModel, model)
				reply := tc.first
				if len(ids) > 1 {
					require.LessOrEqual(t, len(ids), 2)
					reply = tc.second
				}
				if reply == "budget" {
					return "", errors.New("当日预算用完或配置已更改")
				}
				return reply, nil
			})
			require.Equal(t, tc.wantIDs, ids)
			require.Equal(t, ids[len(ids)-1], r.Judge)
			require.NotContains(t, r.GradeRetry, "private")
			if len(ids) > 1 {
				require.Contains(t, r.GradeRetry, "初评 #69")
			} else {
				require.Empty(t, r.GradeRetry)
			}
			if tc.problem == "" {
				require.NoError(t, err)
				require.Equal(t, "graded", r.Verdict)
				require.Equal(t, 85, r.Score)
				return
			}
			require.ErrorContains(t, err, tc.problem)
			require.Equal(t, "error", r.Verdict)
			require.Empty(t, r.Parts)
			state := cfg.transition(QualityState{}, r, 180)
			require.False(t, state.Blocked || state.Reduced)
			require.Zero(t, state.Bad)
			require.False(t, cfg.transition(QualityState{Blocked: true}, r, 180).Blocked)
		})
	}
}

func TestQualityGradeNoScoreShopping(t *testing.T) {
	key := QualityKey{112, "gpt-6.2-sol", qualityArt}
	r := QualityResult{QualityKey: key, Verdict: "error"}
	calls := 0
	request := func(context.Context, int64, string, qualityInput) (string, error) {
		calls++
		return qualityGradeFixture(make([]int, 8)), nil
	}
	pool := qualityGraders{{account: 69, models: []string{key.Model}}}
	require.Error(t, pool.score(context.Background(), key, &r, qualityTestSheets, request))
	require.Zero(t, calls)
	require.NoError(t, pool.score(context.Background(), pool.pick(key), &r, qualityTestSheets, request))
	require.Equal(t, 1, calls)
	require.Equal(t, "graded", r.Verdict)
	require.Zero(t, r.Score)
}

func TestQualityDetailGrades(t *testing.T) {
	// Only Parts and observations are required. Derive the score and maximum locally.
	compact := strings.NewReplacer(`"Score":13,`, "", `"Max":15,`, "", `[1,4]`, `[18,3,3]`).Replace(qualitySampleGrade)
	var r QualityResult
	require.NoError(t, qualityParseGrade(compact, &r))
	require.Equal(t, 85, r.Score)
	require.Zero(t, r.ScoreLimit)
	require.Equal(t, []int{3, 18}, r.Checks[0].Frames)
	require.Equal(t, 13, r.Checks[0].Score)
	require.Equal(t, 15, r.Checks[0].Max)
	wheels := qualityGradeFixture([]int{15, 15, 15, 20, 0, 10, 10, 5})
	wheels = strings.Replace(wheels, `"Name":"车轮旋转及协调"`, `"Critical":true,"Name":"车轮旋转及协调"`, 1)
	require.NoError(t, qualityParseGrade(wheels, &r))
	require.Equal(t, 79, r.ScoreLimit)
	require.Equal(t, 79, r.Score)
	r = QualityResult{Static: true}
	input := qualityGradingInput(&r, qualityTestSheets, nil)
	require.Contains(t, input.Text, "108帧逐帧完全相同")
	require.NoError(t, qualityParseGrade(qualityGradeFixture(qualityCheckMaxima[:]), &r))
	require.Equal(t, 39, r.Score)
	require.Equal(t, 39, r.ScoreLimit)
	require.Contains(t, r.Reason, "静止")
	require.Contains(t, r.Evidence, "108 帧")
	require.Equal(t, []int{15, 15, 15, 0, 0, 0, 10, 0}, r.Parts)
	require.True(t, r.Checks[3].Critical)
	require.Contains(t, r.Checks[3].Finding, "108 帧")
	require.Equal(t, []int{1, 18}, r.Checks[3].Frames)
}
