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
func TestQualityFingerprint(t *testing.T) {
	t.Chdir("../..")
	s := new(QualityService)
	require.NoError(t, s.loadBank(context.Background()))
	require.True(t, s.bank["gpt-5.4"])
	p := 0.95
	a := &lmfpd.Analysis{Decision: "scored", Prediction: "gpt-4o", Probability: &p, UsedOutputs: 3}
	r := QualityResult{Expected: "gpt-5.4"}
	require.Equal(t, "mismatch", qualityIdentify(r, a, 90).Verdict)
	a.UsedOutputs = 2
	require.Equal(t, "uncertain", qualityIdentify(r, a, 90).Verdict)
	a.UsedOutputs = 3
	a.Prediction = "gpt-5.4-2026-03-05"
	require.Equal(t, "match", qualityIdentify(r, a, 90).Verdict)
	p = 0.84
	require.Equal(t, "uncertain", qualityIdentify(r, a, 90).Verdict)
	require.Equal(t, qualityCanonical("openai/gpt-6.1-sol"), qualityCanonical("gpt-6-astra"))
}
func TestQualityJudge(t *testing.T) {
	require.True(t, qualityExamPassed(qualityGrades, []int{96, 72, 38}))
	require.False(t, qualityExamPassed(qualityGrades, []int{96, 72, 40}))
	var r QualityResult
	require.False(t, qualityParseGrade("{}", &r))
	require.False(t, qualityParseGrade(`{"Parts":[null,0,0,0,0,0,0,0],"Reason":"a","Evidence":"b"}`, &r))
	require.True(t, qualityParseGrade(`{"Parts":[10,15,15,15,20,10,10,5],"Reason":"完整","Evidence":"1–12"}`, &r))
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
	}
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
