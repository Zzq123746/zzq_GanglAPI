//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func overloadTestAccounts(count int) []service.Account {
	var accounts []service.Account
	for id := 1; id <= count; id++ {
		accounts = append(accounts, service.Account{
			ID: int64(id), Priority: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"access_token": "token"},
		})
	}
	return accounts
}

func TestOpenAIResponsesOAuthOverloadFailover(t *testing.T) {
	const overload = `{"error":{"message":"Our servers are currently overloaded. Please try again later."}}`
	for _, tt := range []struct {
		name         string
		poolSize     int
		maxSwitches  int
		upstreamCode int
		failures     int
		wantStatus   int
		wantAccounts []int64
	}{
		{"alternate handles the request", 2, 1, 503, 1, 200, []int64{1, 2}},
		{"single account can recover", 1, 1, 503, 1, 200, []int64{1, 1}},
		{"single account exhausts retries", 1, 10, 503, 4, 503, []int64{1, 1, 1, 1}},
		{"switching disabled", 2, 0, 503, 1, 200, []int64{1, 1}},
		{"429 retains same account backoff", 2, 1, 429, 1, 200, []int64{1, 1}},
		{"all eligible accounts overloaded", 3, 10, 503, 3, 503, []int64{1, 2, 3}},
		{"switch budget exhausted", 3, 1, 503, 2, 503, []int64{1, 2}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var answers []*http.Response
			for i := 0; i < tt.failures; i++ {
				answers = append(answers, &http.Response{
					StatusCode: tt.upstreamCode,
					Header:     http.Header{"Retry-After-Ms": {"1"}, "Content-Type": {"application/json"}},
					Body:       io.NopCloser(strings.NewReader(overload)),
				})
			}
			upstream := newAstraProCapturedUpstream(append(answers, astra200())...)
			h := newOpenAIResponsesFailoverHandlerWithAccounts(t, upstream, overloadTestAccounts(tt.poolSize))
			h.maxAccountSwitches = tt.maxSwitches
			c, rec := newAstraProFailoverContext(t, astraProRequestBody)
			h.Responses(c)
			_, ids, _ := upstream.snapshot()
			require.Equal(t, tt.wantAccounts, ids)
			require.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusOK {
				require.Contains(t, rec.Body.String(), "resp_astra")
			} else {
				require.Contains(t, rec.Body.String(), "overloaded")
			}
		})
	}
}
