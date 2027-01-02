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
		{strings.Replace(qualitySampleGrade, `"Chain"`, `"omitted"`, 1), "缺少链条证据"},
		{qualityChainFixture(qualityCheckMaxima[:], "missing"), "缺少链条证据"},
		{strings.Replace(qualitySampleGrade, `"Frame":6`, `"Frame":1`, 1), "Chain 帧号"},
		{strings.Replace(qualitySampleGrade, `"Frame":6`, `"Frame":5`, 1), "Chain 帧号"},
		{strings.Replace(qualitySampleGrade, `"State":`, `"state":"missing","State":`, 1), "重复字段"},
		{strings.Replace(qualitySampleGrade, `"connected"`, `"invalid"`, 1), "链条 State"},
		{strings.Replace(qualitySampleGrade, "牙盘到后轴有两条平行的传动线", " ", 1), "链条 Finding"},
		{strings.Replace(qualitySampleGrade, "牙盘到后轴有两条平行的传动线", `\u0000`, 1), "链条 Finding"},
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
		{"missing chain evidence", all, strings.Replace(qualitySampleGrade, `"Chain"`, `"omitted"`, 1), qualitySampleGrade, []int64{69, 127}, ""},
		{"missing road evidence", all, strings.Replace(qualitySampleGrade, `"Road"`, `"omitted"`, 1), qualitySampleGrade, []int64{69, 127}, ""},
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

func TestQualityChainGrade(t *testing.T) {
	for _, tc := range []struct {
		name               string
		states             []string
		parts              []int
		static             bool
		bike, score, limit int
	}{
		{"all missing", []string{"missing", "missing", "missing", "missing"}, qualityCheckMaxima[:], false, 8, 79, 79},
		{"two distinct faults", []string{"unclear", "broken", "connected", "missing"}, qualityCheckMaxima[:], false, 8, 79, 79},
		{"occlusion", []string{"unclear", "connected", "unclear", "connected"}, qualityCheckMaxima[:], false, 15, 100, 0},
		{"one gap", []string{"broken", "connected", "unclear", "connected"}, qualityCheckMaxima[:], false, 15, 100, 0},
		{"lower score stays", []string{"broken", "broken", "broken", "broken"}, []int{10, 5, 10, 10, 10, 10, 10, 5}, false, 5, 70, 79},
		{"static cap wins", []string{"missing", "missing", "missing", "missing"}, qualityCheckMaxima[:], true, 8, 39, 39},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := qualityChainFixture(tc.parts, tc.states...)
			for _, model := range []string{"gpt-6.2-sol", "gpt-6.3-astra"} {
				r := QualityResult{QualityKey: QualityKey{112, model, qualityArt}, Static: tc.static}
				require.NoError(t, qualityParseGrade(raw, &r))
				require.Equal(t, tc.score, r.Score)
				require.Equal(t, tc.limit, r.ScoreLimit)
				require.Equal(t, tc.bike, r.Parts[1])
				require.Equal(t, tc.bike, r.Checks[1].Score)
				require.False(t, r.Checks[1].Critical)
				require.Len(t, r.Checks[1].Chain, 4)
				if tc.limit == 79 {
					require.Contains(t, r.Reason, "链条缺失或断开")
				}
			}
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

func TestQualityRoadGrade(t *testing.T) {
	full := qualityGradeFixture(qualityCheckMaxima[:])
	for _, tc := range []struct {
		name, raw   string
		states      [3]string
		static      bool
		want, limit int
	}{
		{"no road", full, [3]string{"no_road", "no_road", "no_road"}, false, 100, 0},
		{"normal riding", full, [3]string{"centered", "centered", "centered"}, false, 100, 0},
		{"ambiguous edges", full, [3]string{"unclear", "no_road", "unclear"}, false, 100, 0},
		{"one wobble", full, [3]string{"centered", "off_center", "unclear"}, false, 100, 0},
		{"two clear offsets", full, [3]string{"off_center", "unclear", "off_center"}, false, 89, 89},
		{"lower score stays", qualitySampleGrade, [3]string{"off_center", "off_center", "off_center"}, false, 85, 89},
		{"chain cap wins", qualityChainFixture(qualityCheckMaxima[:], "missing", "broken", "connected", "connected"), [3]string{"off_center", "off_center", "centered"}, false, 79, 79},
		{"static cap wins", full, [3]string{"off_center", "off_center", "off_center"}, true, 39, 39},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := tc.raw
			for _, state := range tc.states {
				raw = strings.Replace(raw, "centered", strings.ToUpper(state), 1)
			}
			for _, model := range []string{"gpt-6.2-sol", "gpt-6.3-astra"} {
				r := QualityResult{QualityKey: QualityKey{112, model, qualityArt}, Static: tc.static}
				require.NoError(t, qualityParseGrade(raw, &r))
				require.Equal(t, tc.want, r.Score)
				require.Equal(t, tc.limit, r.ScoreLimit)
				require.Len(t, r.Checks[6].Road, 3)
				for i, state := range tc.states {
					require.Equal(t, state, r.Checks[6].Road[i].State)
				}
				if tc.limit == 89 {
					require.Contains(t, r.Reason, "偏离道路中部")
					require.False(t, r.Checks[6].Critical)
				}
			}
		})
	}
}

func TestQualityRoadEvidence(t *testing.T) {
	for _, tc := range []struct{ old, replacement, problem string }{
		{"\"Road\"", "\"omitted\"", "缺少骑行位置证据"},
		{"\"Road\"", "\"road\":[],\"Road\"", "重复字段"},
		{"\"Chain\"", "\"Road\":[],\"Chain\"", "仅第 7 项"},
		{"\"Frame\":9,", "\"Frame\":3,", "Road 帧号"},
		{"\"Frame\":9,", "\"Frame\":6,", "Road 帧号"},
		{"\"Frame\":15,", "\"Frame\":19,", "Road 帧号"},
		{"\"Frame\":3,", "\"Frame\":0,", "Road 帧号"},
		{"\"Frame\":3,", "\"frame\":1,\"Frame\":3,", "重复字段"},
		{"centered", "unknown", "骑行位置 State"},
		{"车轮落在两侧路沿之间的中部", "  ", "骑行位置 Finding"},
		{"车轮落在两侧路沿之间的中部", strings.Repeat("字", 81), "骑行位置 Finding"},
	} {
		var r QualityResult
		require.ErrorContains(t, qualityParseGrade(strings.Replace(qualitySampleGrade, tc.old, tc.replacement, 1), &r), tc.problem)
		require.Empty(t, r.Checks)
	}
	var r QualityResult
	raw := strings.NewReplacer("\"Frame\":3,", "\"Frame\":18,", "\"Frame\":15,", "\"Frame\":1,").Replace(qualitySampleGrade)
	require.NoError(t, qualityParseGrade(raw, &r))
	require.Equal(t, 1, r.Checks[6].Road[0].Frame)
	require.Equal(t, 18, r.Checks[6].Road[2].Frame)
}
