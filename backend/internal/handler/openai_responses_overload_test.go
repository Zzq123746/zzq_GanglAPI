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

func TestOpenAIResponsesOAuthOverloadFailover(t *testing.T) {
	const overload = `{"error":{"message":"Our servers are currently overloaded. Please try again later."}}`
	for _, tt := range []struct {
		name        string
		poolSize    int
		maxSwitches int
		status      int
		expected    []int64
	}{
		{"alternate handles the request", 2, 1, 503, []int64{1, 2}},
		{"single account can recover", 1, 1, 503, []int64{1, 1}},
		{"switch budget respected", 2, 0, 503, []int64{1, 1}},
		{"429 retains same account backoff", 2, 1, 429, []int64{1, 1}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			upstream := newAstraProCapturedUpstream(&http.Response{
				StatusCode: tt.status,
				Header:     http.Header{"Retry-After-Ms": []string{"1"}, "Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(overload)),
			}, astra200())
			var accounts []service.Account
			for id := 1; id <= tt.poolSize; id++ {
				accounts = append(accounts, service.Account{
					ID: int64(id), Priority: id, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
					Status: service.StatusActive, Schedulable: true, Credentials: map[string]any{"access_token": "token"},
				})
			}
			h := newOpenAIResponsesFailoverHandlerWithAccounts(t, upstream, accounts)
			h.maxAccountSwitches = tt.maxSwitches
			c, rec := newAstraProFailoverContext(t, astraProRequestBody)
			h.Responses(c)
			_, ids, _ := upstream.snapshot()
			require.Equal(t, tt.expected, ids)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Contains(t, rec.Body.String(), "resp_astra")
		})
	}
}
