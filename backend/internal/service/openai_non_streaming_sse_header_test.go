package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func newJSONBodyWithSSEContentTypeResponse(body string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestHandleNonStreamingResponseStopsAtCompletedFrame(t *testing.T) {
	for _, tc := range []struct {
		name        string
		passthrough bool
		header      bool
		terminal    string
	}{
		{"native", false, true, "data: {\"type\":\"response.completed\",\"response\":"},
		{"oauth without content type", true, false, "event: response.done\r\ndata: {\"response\":"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			resp := newJSONBodyWithSSEContentTypeResponse("")
			if !tc.header {
				resp.Header.Del("Content-Type")
			}
			// A Codex bare error can still be followed by a successful completion.
			// Fail if either bridge asks for another read after the final blank line.
			body := "data: {\"type\":\"error\"}\n\n" + tc.terminal +
				`{"id":"resp_done","usage":{"input_tokens":3,"output_tokens":4}}}` + "\r\n\r\n"
			resp.Body = io.NopCloser(io.MultiReader(iotest.OneByteReader(strings.NewReader(body)), iotest.ErrReader(io.ErrUnexpectedEOF)))
			svc := &OpenAIGatewayService{cfg: &config.Config{}}
			account := &Account{ID: 1, Type: AccountTypeOAuth, Platform: PlatformOpenAI}
			var usage *OpenAIUsage
			if tc.passthrough {
				result, err := svc.handleNonStreamingResponsePassthrough(context.Background(), resp, c, account, "gpt-5.4", "gpt-5.4")
				require.NoError(t, err)
				usage = result.usage
			} else {
				result, err := svc.handleNonStreamingResponse(context.Background(), resp, c, account, "gpt-5.4", "gpt-5.4")
				require.NoError(t, err)
				usage = result.usage
			}
			require.Equal(t, 3, usage.InputTokens)
			require.Equal(t, 4, usage.OutputTokens)
			require.Equal(t, "resp_done", gjson.Get(rec.Body.String(), "id").String())
		})
	}
}

func TestReadOpenAINonStreamingBodyBoundaries(t *testing.T) {
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	event := "event: response.completed\ndata: {\"response\":\ndata: {\"id\":\"" + strings.Repeat("x", 8192) + "\"}}\n\n"
	read := func(data string, limit int) ([]byte, *httptest.ResponseRecorder, error) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		svc.cfg.Gateway.UpstreamResponseReadMaxBytes = int64(limit)
		resp := newJSONBodyWithSSEContentTypeResponse("")
		resp.Body = io.NopCloser(io.MultiReader(strings.NewReader(data), iotest.ErrReader(io.ErrUnexpectedEOF)))
		body, err := svc.readOpenAINonStreamingBody(resp, c, nil)
		return body, rec, err
	}
	body, _, err := read(event, len(event))
	require.NoError(t, err)
	require.Equal(t, event, string(body))
	_, rec, err := read(event, len(event)-1)
	require.ErrorIs(t, err, ErrUpstreamResponseBodyTooLarge)
	require.Equal(t, http.StatusBadGateway, rec.Code)
	for _, partial := range []string{
		strings.TrimSuffix(event, "\n"),
		"data: {\"type\":\"response.completed\",\"response\":{\n\n",
		"event: response.completed\ndata: {\"type\":\"response.created\",\"response\":{}}\n\n",
		"data: {\"type\":\"response.completed\"}\n\n",
	} {
		_, _, err := read(partial, len(event))
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	}
}

func TestHandleNonStreamingResponse_JSONBodyWithSSEContentTypeKeepsUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := `{"id":"resp_json_sse","object":"response","model":"gpt-5.4","status":"completed",` +
		`"output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}],` +
		`"usage":{"input_tokens":11,"output_tokens":22,"total_tokens":33}}`
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponse(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 11, result.InputTokens)
	require.Equal(t, 22, result.OutputTokens)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.Equal(t, "resp_json_sse", gjson.Get(rec.Body.String(), "id").String())
	require.Equal(t, "hello", gjson.Get(rec.Body.String(), "output.0.content.0.text").String())
}

func TestHandleNonStreamingResponsePassthrough_JSONBodyWithSSEContentTypeKeepsUsage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := `{"id":"resp_json_sse_passthrough","object":"response","model":"gpt-5.4","status":"completed",` +
		`"output":[{"type":"message","content":[{"type":"output_text","text":"hello"}]}],` +
		`"usage":{"input_tokens":7,"output_tokens":9,"total_tokens":16}}`
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponsePassthrough(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 7, result.InputTokens)
	require.Equal(t, 9, result.OutputTokens)
	require.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	require.Equal(t, "resp_json_sse_passthrough", gjson.Get(rec.Body.String(), "id").String())
	require.Equal(t, "hello", gjson.Get(rec.Body.String(), "output.0.content.0.text").String())
}

func TestHandleNonStreamingResponse_SSEContentTypeWithoutJSONUsageStillUsesSSEBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := `{"id":"resp_no_usage","object":"response","model":"gpt-5.4","status":"completed","output":[]}`
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponse(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	// No JSON usage exists, so the request keeps the legacy SSE-bridge path.
	require.Zero(t, result.InputTokens)
	require.Zero(t, result.OutputTokens)
	require.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
	require.Contains(t, rec.Body.String(), "resp_no_usage")
}

func TestHandleNonStreamingResponsePassthrough_SSEContentTypeWithoutJSONUsageStillUsesSSEBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := `{"id":"resp_no_usage_passthrough","object":"response","model":"gpt-5.4","status":"completed","output":[]}`
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponsePassthrough(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Zero(t, result.InputTokens)
	require.Zero(t, result.OutputTokens)
	require.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
	require.Contains(t, rec.Body.String(), "resp_no_usage_passthrough")
}

func TestHandleNonStreamingResponse_SSEBodyWithSSEContentTypeUsesSSEBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := "event: response.completed\n" +
		`data: {"type":"response.completed","response":{"id":"resp_sse","usage":{"input_tokens":3,"output_tokens":4}}}` + "\n\n"
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponse(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 3, result.InputTokens)
	require.Equal(t, 4, result.OutputTokens)
	require.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
	require.Equal(t, "resp_sse", gjson.Get(rec.Body.String(), "id").String())
}

func TestHandleNonStreamingResponsePassthrough_SSEBodyWithSSEContentTypeUsesSSEBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)

	body := "event: response.completed\n" +
		`data: {"type":"response.completed","response":{"id":"resp_sse_passthrough","usage":{"input_tokens":5,"output_tokens":6}}}` + "\n\n"
	svc := &OpenAIGatewayService{cfg: &config.Config{}}
	resp := newJSONBodyWithSSEContentTypeResponse(body)

	result, err := svc.handleNonStreamingResponsePassthrough(context.Background(), resp, c, &Account{ID: 1, Type: AccountTypeAPIKey}, "gpt-5.4", "gpt-5.4")
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, 5, result.InputTokens)
	require.Equal(t, 6, result.OutputTokens)
	require.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
	require.Equal(t, "resp_sse_passthrough", gjson.Get(rec.Body.String(), "id").String())
}
