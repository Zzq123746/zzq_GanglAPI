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

const qualitySampleGrade = `{"Parts":[13,14,13,16,9,8,8,4],"Reason":"姿势自然","Evidence":"第 1–4 帧双脚交替"}`

func TestQualityGradeFormats(t *testing.T) {
	for _, raw := range []string{
		qualitySampleGrade,
		"```json\n" + qualitySampleGrade + "\n```",
		"评分结果如下\n" + qualitySampleGrade + "\n以上为评分。",
		`{"parts":["13",14.0,13,16,9,8,8,4],"reason":"姿势自然","evidence":["第 1–4 帧双脚交替","第 5 帧踏板转动"],"total":100}`,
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
	sheet := []byte("same twelve frames")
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
			err := tc.pool.score(context.Background(), first, &r, sheet, func(_ context.Context, id int64, model string, input qualityInput) (string, error) {
				ids = append(ids, id)
				require.NotEqual(t, key.Account, id)
				require.Equal(t, [][]byte{sheet}, input.Images)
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
		return `{"Parts":[0,0,0,0,0,0,0,0],"Reason":"无主体","Evidence":"第 1–12 帧均为空白"}`, nil
	}
	pool := qualityGraders{{account: 69, models: []string{key.Model}}}
	require.Error(t, pool.score(context.Background(), key, &r, nil, request))
	require.Zero(t, calls)
	require.NoError(t, pool.score(context.Background(), pool.pick(key), &r, nil, request))
	require.Equal(t, 1, calls)
	require.Equal(t, "graded", r.Verdict)
	require.Zero(t, r.Score)
}
