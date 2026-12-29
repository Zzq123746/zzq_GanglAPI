//go:build unit

package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	lmfpd "github.com/Ikaleio/dubias/sdk/go"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestQualityPolicy(t *testing.T) {
	c := defaultQualityConfig()
	require.NoError(t, c.validate())
	c.Mode = "auto"
	r := QualityResult{Verdict: "graded", Score: 39, Created: time.Now(), Version: "a"}
	s := c.transition(QualityState{}, r, 180)
	require.True(t, s.Blocked)
	require.Equal(t, 10*time.Minute, s.Next.Sub(r.Created))
	r.Score = 90
	s = c.transition(s, r, 180)
	require.True(t, s.Blocked)
	require.Equal(t, 30*time.Minute, s.Next.Sub(r.Created))
	s = c.transition(s, r, 180)
	require.False(t, s.Blocked)
	r.Score = 45
	s = c.transition(s, r, 180)
	require.False(t, s.Blocked)
	s = c.transition(s, r, 180)
	require.True(t, s.Reduced)
	s = c.transition(s, r, 180)
	require.True(t, s.Blocked)
	r.Verdict = "error"
	s = c.transition(s, r, 180)
	require.True(t, s.Blocked)
	r.Verdict = "mismatch"
	c.Scope = "account"
	s = c.transition(QualityState{}, r, 60)
	require.True(t, s.Blocked && s.Wide)
	c.Mode = "observe"
	require.False(t, c.transition(QualityState{}, r, 60).Blocked)
	c.Rules = []QualityRule{{Group: 1, Fingerprint: 60}, {Account: 3, Fingerprint: 180}}
	require.Equal(t, 180, c.rule(&Account{ID: 3, GroupIDs: []int64{1}}).Fingerprint)
}
func TestQualityIndependentGate(t *testing.T) {
	a := &Account{ID: 32, Platform: PlatformOpenAI, Status: StatusActive, Schedulable: true}
	old := activeQualityGates.Load()
	defer activeQualityGates.Store(old)
	g := qualityGates{{32, "gpt-5.4"}: 2}
	activeQualityGates.Store(&g)
	require.False(t, a.IsSchedulableForModel("gpt-5.4"))
	require.True(t, a.IsSchedulableForModel("gpt-5.5"))
	require.True(t, a.nativeSchedulable())
	g = qualityGates{{32, "*"}: 2}
	activeQualityGates.Store(&g)
	require.False(t, a.IsSchedulable())
	a.Schedulable = false
	activeQualityGates.Store(nil)
	require.False(t, a.IsSchedulable())
}

func TestQualityPoolMinimum(t *testing.T) {
	ctx := context.Background()
	cfg := defaultQualityConfig()
	cfg.Models = []QualityModel{{Model: "gpt-6.2-sol"}, {Model: "gpt-6.3-astra"}}
	old := activeQualityGates.Load()
	defer activeQualityGates.Store(old)
	activeQualityGates.Store(nil)
	var pool []Account
	for id := int64(1); id <= 3; id++ {
		require.ErrorIs(t, cfg.checkPool(ctx, pool), qualityPoolPause(len(pool)))
		pool = append(pool, Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true})
	}
	require.NoError(t, cfg.checkPool(ctx, pool), "new accounts can bootstrap before their first test")
	require.ErrorIs(t, cfg.checkPool(ctx, []Account{pool[0], pool[1], pool[1]}), qualityPoolPause(2))
	until := time.Now().Add(time.Hour)
	for _, change := range []func(*Account){
		func(a *Account) { a.Schedulable = false },
		func(a *Account) { a.OverloadUntil = &until },
		func(a *Account) { a.TempUnschedulableUntil = &until },
		func(a *Account) { a.Platform = PlatformAnthropic },
		func(a *Account) { a.Extra = map[string]any{"codex_5h_used_percent": 95.0} },
		func(a *Account) { a.Extra = map[string]any{"codex_7d_used_percent": 100.0} },
	} {
		third := pool[2]
		change(&third)
		require.ErrorIs(t, cfg.checkPool(ctx, []Account{pool[0], pool[1], third}), qualityPoolPause(2))
	}
	activeQualityGates.Store(&qualityGates{{3, "gpt-6.2-sol"}: 2})
	require.NoError(t, cfg.checkPool(ctx, pool), "the other configured model remains healthy")
	activeQualityGates.Store(&qualityGates{{3, "gpt-6.2-sol"}: 2, {3, "gpt-6.3-astra"}: 1})
	require.ErrorIs(t, cfg.checkPool(ctx, pool), qualityPoolPause(2))
	activeQualityGates.Store(&qualityGates{{3, "*"}: 2})
	require.ErrorIs(t, cfg.checkPool(ctx, pool), qualityPoolPause(2))
}

func TestQualityFingerprint(t *testing.T) {
	t.Chdir("../..")
	s := new(QualityService)
	require.NoError(t, s.loadBank(context.Background()))
	require.True(t, s.bank["gpt-5.4"])
	p := 0.95
	a := &lmfpd.Analysis{Decision: "scored", Prediction: "gpt-4o", Probability: &p, UsedOutputs: 3}
	r := QualityResult{Expected: "gpt-5.4"}
	require.Equal(t, "mismatch", defaultQualityConfig().identify(r, a).Verdict)
	a.UsedOutputs = 2
	require.Equal(t, "uncertain", defaultQualityConfig().identify(r, a).Verdict)
	a.UsedOutputs = 3
	a.Prediction = "gpt-5.4-2026-03-05"
	require.Equal(t, "match", defaultQualityConfig().identify(r, a).Verdict)
	p = 0.84
	require.Equal(t, "uncertain", defaultQualityConfig().identify(r, a).Verdict)
	require.Equal(t, qualityCanonical("openai/gpt-6.1-sol"), qualityCanonical("gpt-6-astra"))
}
func TestQualityJudge(t *testing.T) {
	var r QualityResult
	require.Error(t, qualityParseGrade("{}", &r))
	require.Error(t, qualityParseGrade(`{"Parts":[null,0,0,0,0,0,0,0],"Reason":"a","Evidence":"b"}`, &r))
	require.NoError(t, qualityParseGrade(`{"Parts":[10,15,15,15,20,10,10,5],"Reason":"完整","Evidence":"1–12"}`, &r))
	require.Equal(t, 100, r.Score)
	for _, g := range qualityGrades {
		_, err := os.Stat("../../" + qualityOriginal(g))
		require.NoError(t, err)
	}
}
func TestQualityPayload(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set(qualityInputKey, qualityInput{Text: "自定义", Images: [][]byte{{1, 2, 3}}})
	for _, chat := range []bool{true, false} {
		m := map[string]any{}
		applyQualityPrompt(c, m, chat)
		data, err := json.Marshal(m)
		require.NoError(t, err)
		require.Contains(t, string(data), "data:image/jpeg;base64,AQID")
		require.Contains(t, string(data), "自定义")
		if chat {
			require.NotContains(t, m, "instructions")
		} else {
			require.Contains(t, m["instructions"], qualityGradeFormat)
		}
	}
	c.Set(qualityInputKey, qualityInput{Text: "fingerprint"})
	payload := map[string]any{"instructions": "original"}
	applyQualityPrompt(c, payload, false)
	require.Equal(t, "original", payload["instructions"])
}

func TestQualityFixedAccountResponse(t *testing.T) {
	c, w := newTestContext()
	c.Set(qualityInputKey, qualityInput{Text: "probe-only", Images: [][]byte{{1, 2, 3}}})
	upstream := &queuedHTTPUpstream{responses: []*http.Response{newJSONResponse(200, successfulResponsesProbeSSE)}}
	tester := &AccountTestService{httpUpstream: upstream}
	a := &Account{ID: 3, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test-token"}}
	require.NoError(t, tester.testOpenAIAccountConnection(c, a, "gpt-5.6", "", ""))
	require.Len(t, upstream.requests, 1)
	raw, err := io.ReadAll(upstream.requests[0].Body)
	require.NoError(t, err)
	require.Contains(t, string(raw), "probe-only")
	require.Contains(t, string(raw), qualityExpected(a, "gpt-5.6"))
	require.Equal(t, "gpt-5.6-sol", qualityExpected(a, "gpt-5.6"))
	require.Contains(t, string(raw), "input_image")
	text, msg := parseTestSSEOutput(w.Body.String())
	require.Empty(t, msg)
	require.NotEmpty(t, text)
}

func TestQualityGradersFromDubias(t *testing.T) {
	c := defaultQualityConfig()
	// Upgrades must ignore both an old candidate list and an obsolete judge model.
	require.NoError(t, json.Unmarshal([]byte(`{"Mode":"auto","Judges":[999],"JudgeModel":"removed","Rubric":"old exam"}`), &c))
	c.Models = []QualityModel{{Model: "gpt-6.2-sol"}, {Model: "gpt-6.3-astra"}}
	c.Rules = []QualityRule{{Account: 2, Models: []string{"gpt-6.3-astra"}}, {Account: 3, Disabled: true}}
	require.NoError(t, c.validate())
	data, err := json.Marshal(c)
	require.NoError(t, err)
	for _, key := range []string{"Judges", "JudgeModel", "Rubric"} {
		require.NotContains(t, string(data), key)
	}

	b := &qualityBatch{qualitySettings: qualitySettings{Config: c}, states: map[QualityKey]QualityState{}}
	for id := int64(1); id <= 4; id++ {
		a := Account{ID: id, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: id != 4}
		b.accounts = append(b.accounts, a)
		for _, m := range c.Models {
			k := QualityKey{id, m.Model, qualityFP}
			b.states[k] = QualityState{QualityResult: QualityResult{QualityKey: k, Expected: qualityExpected(&a, m.Model), Verdict: "match", Confidence: 90, Valid: 3, Created: time.Now()}, Next: time.Now().Add(time.Hour)}
		}
	}
	pool := b.graderPool(context.Background())
	require.Equal(t, qualityGraders{{1, []string{"gpt-6.2-sol", "gpt-6.3-astra"}}, {2, []string{"gpt-6.3-astra"}}}, pool)
	first, second := QualityKey{1, "gpt-6.2-sol", qualityArt}, QualityKey{2, "gpt-6.2-sol", qualityArt}
	require.Equal(t, QualityKey{2, "gpt-6.3-astra", qualityFP}, pool.pick(first))
	require.Equal(t, QualityKey{1, "gpt-6.2-sol", qualityFP}, pool.pick(second))
	require.Zero(t, pool[:1].pick(first))
	require.Zero(t, pool[:0].pick(first))

	k := QualityKey{2, "gpt-6.3-astra", qualityFP}
	passed := b.states[k]
	for _, change := range []func(*QualityState){
		func(s *QualityState) { s.Verdict = "mismatch" },
		func(s *QualityState) { s.Verdict = "uncertain" },
		func(s *QualityState) { s.Confidence = 89.99 },
		func(s *QualityState) { s.Valid = 2 },
		func(s *QualityState) { s.Blocked = true },
		func(s *QualityState) { s.Expected = "old-mapping" },
		func(s *QualityState) { s.Next = time.Now().Add(-time.Second) },
	} {
		v := passed
		change(&v)
		b.states[k] = v
		require.Zero(t, b.graderPool(context.Background()).pick(first))
	}
	delete(b.states, k)
	require.Zero(t, b.graderPool(context.Background()).pick(first))
}

func TestQualityGraderAcrossScanBoundary(t *testing.T) {
	loc := time.FixedZone("UTC+8", 8*60*60)
	at := func(hour, minute int) time.Time { return time.Date(2026, 12, 29, hour, minute, 0, 0, loc) }
	cfg := defaultQualityConfig()
	a := &Account{ID: 190, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	model := "gpt-6.3-astra"
	k := QualityKey{a.ID, model, qualityFP}
	r := QualityResult{QualityKey: k, Expected: qualityExpected(a, model), Verdict: "match", Valid: 3, Confidence: 97, Created: at(22, 47)}
	state := cfg.transition(QualityState{}, r, 180)
	require.True(t, state.Next.Equal(at(23, 0)), "the scan still runs on its original schedule")
	require.True(t, state.GradeUntil.Equal(at(25, 47)))
	b := qualityBatch{qualitySettings: qualitySettings{Config: cfg}, states: map[QualityKey]QualityState{k: state}}
	for _, now := range []time.Time{at(22, 59), at(23, 0), at(23, 15), at(25, 46)} {
		require.Empty(t, b.graderProblem(a, model, now))
	}
	require.Contains(t, b.graderProblem(a, model, at(25, 47)), "到期")
	b.Config.Rules = []QualityRule{{Account: a.ID, Fingerprint: 60}}
	require.Contains(t, b.graderProblem(a, model, at(23, 47)), "到期")
	state.Blocked = true
	b.states[k] = state
	require.Contains(t, b.graderProblem(a, model, at(23, 15)), "停调")
	newResult := r
	newResult.Created, newResult.Verdict = at(23, 2), "mismatch"
	b.states[k] = cfg.transition(state, newResult, 180)
	require.False(t, b.states[k].GradeUntil.After(at(23, 2)))
	require.NotEmpty(t, b.graderProblem(a, model, at(23, 3)), "a newer result supersedes the previous pass")
	cfg.Fingerprint = 0
	require.True(t, cfg.transition(QualityState{}, r, 0).GradeUntil.Equal(at(25, 47)))
}

func TestQualityFingerprintOrder(t *testing.T) {
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	weak, middle, strong := "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra"
	cfg.FingerprintOrder = []string{strong, middle, weak}
	require.NoError(t, cfg.validate())
	for _, tc := range []struct {
		expected, predicted string
		confidence          float64
		valid               int
		verdict             string
		upgraded            bool
	}{
		{weak, strong, 0.91, 3, "match", true},
		{weak, middle, 0.557, 3, "uncertain", false},
		{weak, strong, 0.99, 2, "uncertain", false},
		{weak, middle, 0.90, 3, "match", true},
		{strong, weak, 0.93, 3, "mismatch", false},
		{weak, "gpt-4o", 0.95, 3, "mismatch", false},
		{"gpt-5.4", strong, 0.99, 3, "mismatch", false},
		{weak, weak, 0.91, 3, "match", false},
		{"openai/gpt-6.2-sol-high", strong, 0.99, 3, "match", true},
	} {
		k := QualityKey{6, tc.expected, qualityFP}
		r := cfg.identify(QualityResult{QualityKey: k, Expected: tc.expected, Created: time.Now()}, &lmfpd.Analysis{Decision: "scored", Prediction: tc.predicted, UsedOutputs: tc.valid, Probability: &tc.confidence})
		require.Equal(t, tc.verdict, r.Verdict)
		require.Equal(t, tc.upgraded, r.Upgraded)
		require.Equal(t, tc.predicted, r.Prediction)
		state := cfg.transition(QualityState{}, r, 180)
		require.Equal(t, tc.verdict == "mismatch", state.Blocked)
		if tc.expected == weak {
			a := Account{ID: 6, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Schedulable: true, Status: StatusActive}
			b := qualityBatch{qualitySettings: qualitySettings{Config: cfg}, states: map[QualityKey]QualityState{k: state}}
			require.Equal(t, tc.verdict == "match", b.canGrade(&a, weak))
		}
	}
	cfg.FingerprintOrder = []string{weak, strong}
	require.True(t, cfg.acceptsUpgrade(strong, weak))
	require.False(t, cfg.acceptsUpgrade(weak, strong))
	cfg.FingerprintOrder = nil
	require.False(t, cfg.acceptsUpgrade(weak, strong))
	cfg.FingerprintOrder = []string{weak, weak + "-high"}
	require.Error(t, cfg.validate())
	cfg.FingerprintOrder = []string{weak}
	require.Error(t, cfg.validate())
}

func TestQualityFingerprintThresholdEvidence(t *testing.T) {
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	const weak, strong = "gpt-6.2-sol", "gpt-6.3-astra"
	cfg.FingerprintOrder = []string{strong, weak}
	p := 0.691
	r := QualityResult{QualityKey: QualityKey{188, strong, qualityFP}, Expected: strong, Created: time.Now()}
	a := &lmfpd.Analysis{Decision: "scored", Prediction: strong, UsedOutputs: 3, Probability: &p}
	got := cfg.identify(r, a)
	require.Equal(t, "uncertain", got.Verdict)
	require.Equal(t, "same", got.Comparison)
	require.Equal(t, 90, got.Threshold)
	require.Contains(t, got.Reason, "维持原调度")
	cfg.Confidence = 60
	got = cfg.identify(r, a)
	require.Equal(t, "match", got.Verdict)
	require.Equal(t, 60, got.Threshold)
	p = 0.60
	require.Equal(t, "match", cfg.identify(r, a).Verdict)
	p = 0.499
	for _, tc := range []struct{ want, predicted, comparison string }{
		{weak, strong, "upgrade"}, {strong, weak, "weaker"}, {weak, "gpt-4o", "unranked"},
	} {
		r.Model, r.Expected, a.Prediction = tc.want, tc.want, tc.predicted
		got = cfg.identify(r, a)
		require.Equal(t, "uncertain", got.Verdict)
		require.Equal(t, tc.comparison, got.Comparison)
		require.False(t, got.Upgraded)
		require.False(t, cfg.transition(QualityState{}, got, 180).Blocked)
		require.True(t, cfg.transition(QualityState{Blocked: true, Good: 1}, got, 180).Blocked)
	}
	a.Probability = nil
	require.Contains(t, cfg.identify(r, a).Reason, "未提供置信度")
	a.UsedOutputs = 2
	require.Contains(t, cfg.identify(r, a).Reason, "有效样本不足")
	a.Decision = "not_model"
	require.Contains(t, cfg.identify(r, a).Reason, "回复特征")
}

func TestQualityAllMonitoredHolds(t *testing.T) {
	cfg := defaultQualityConfig()
	cfg.Mode = "auto"
	const weak, strong = "gpt-6.2-sol", "gpt-6.3-astra"
	cfg.Models = []QualityModel{{Model: weak}, {Model: strong}}
	a := &Account{ID: 190, Platform: PlatformOpenAI, Type: AccountTypeOAuth, GroupIDs: []int64{8}}
	g := qualityGates{{190, weak}: 2, {190, strong}: 1}
	require.False(t, cfg.allMonitoredBlocked(a, g), "reduced priority still allows requests")
	cfg.Rules = []QualityRule{{Group: 8, Models: []string{weak}}}
	require.True(t, cfg.allMonitoredBlocked(a, g))
	cfg.Rules = append(cfg.Rules, QualityRule{Account: 190, Models: []string{strong}})
	require.False(t, cfg.allMonitoredBlocked(a, g))
	g[qualityGate{190, strong}] = 2
	require.True(t, cfg.allMonitoredBlocked(a, g))
	cfg.Rules[1].Disabled = true
	require.False(t, cfg.allMonitoredBlocked(a, g))
	cfg.Rules = nil
	cfg.Mode = "observe"
	require.False(t, cfg.allMonitoredBlocked(a, g))
}

func TestQualityGalleryParticipation(t *testing.T) {
	b := qualityBatch{queued: map[QualityKey]string{}, states: map[QualityKey]QualityState{}}
	var art []qualityJob
	add := func(id int64, model, verdict string, score int) QualityKey {
		k := QualityKey{id, model, qualityArt}
		b.states[k] = QualityState{QualityResult: QualityResult{QualityKey: k, Verdict: verdict, Score: score}}
		art = append(art, qualityJob{key: k, interval: 180})
		return k
	}
	scheduled := add(1, "a", "graded", 86)
	initial := add(2, "a", "", 0)
	single := add(3, "a", "graded", 99)
	b.queued[single] = ""
	add(4, "a", "error", 0)
	add(5, "a", "waiting", 0)
	add(6, "a", "graded", 54)
	hold := add(7, "a", "graded", 91)
	b.states[hold] = QualityState{Blocked: true}
	all1, all2 := add(8, "b", "error", 0), add(9, "b", "graded", 92)
	b.queued[all1], b.queued[all2] = "full", "full"
	add(10, "c", "graded", 80) // The only account due for this model.
	add(11, "a", "graded", 89)
	b.states[QualityKey{11, "a", qualityFP}] = QualityState{Blocked: true}
	b.planGallery(art)
	require.Equal(t, map[QualityKey]bool{scheduled: true, initial: true, all1: true, all2: true}, b.candidates)
	b.states[QualityKey{2, "a", qualityFP}] = QualityState{QualityResult: QualityResult{Verdict: "mismatch"}}
	_, err := b.eligibleArt(context.Background(), art)
	require.NoError(t, err)
	require.NotContains(t, b.candidates, initial)
	require.Contains(t, b.candidates, scheduled, "the other participant can still win this round")
}

func TestQualitySkipPelicanForFingerprintHolds(t *testing.T) {
	const sol, astra = "gpt-6.2-sol", "gpt-6.3-astra"
	one, two := QualityKey{69, sol, qualityFP}, QualityKey{69, astra, qualityFP}
	b := qualityBatch{states: map[QualityKey]QualityState{}}
	test := func() []qualityJob {
		art, err := b.eligibleArt(context.Background(), []qualityJob{
			{key: QualityKey{69, sol, qualityArt}}, {key: QualityKey{69, astra, qualityArt}},
		})
		require.NoError(t, err)
		return art
	}
	b.states[one] = QualityState{QualityResult: QualityResult{Verdict: "mismatch"}}
	jobs := test()
	require.Len(t, jobs, 1, "a confirmed mismatch also skips generation in observe mode")
	require.Equal(t, astra, jobs[0].key.Model)
	b.states[one] = QualityState{QualityResult: QualityResult{Verdict: "match"}, Blocked: true, Good: 1}
	require.Len(t, test(), 1, "a first passing recheck has not released the model yet")
	b.states[two] = QualityState{Blocked: true, Wide: true}
	require.Empty(t, test())
	b.states[one] = QualityState{QualityResult: QualityResult{Verdict: "match"}}
	b.states[two] = QualityState{QualityResult: QualityResult{Verdict: "uncertain"}}
	b.states[QualityKey{69, sol, qualityArt}] = QualityState{Blocked: true, Wide: true}
	require.Len(t, test(), 2, "allow independent pelican recovery and do not mistake low confidence for mismatch")
}
