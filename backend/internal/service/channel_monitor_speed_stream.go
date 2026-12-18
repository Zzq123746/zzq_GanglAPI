package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const (
	monitorSpeedMinTokens   = 32
	monitorSpeedMinDuration = 500 * time.Millisecond
	monitorSpeedMaxTokens   = 1024 // Includes reasoning where the provider counts it.
	monitorSpeedPrompt      = "Write about 120 words in plain English explaining how to take a relaxing daily walk. Use complete sentences, no headings, no tools, and answer directly."
)

// The fixed text-only task is separate from the arithmetic availability probe.
// Only inference controls are inherited; tools, input, token limits and streaming
// flags from a custom health-check body cannot change the speed measurement.
func monitorSpeedRequest(m *ChannelMonitor, model string) (string, []byte, map[string]string, error) {
	adapter, mode, ok := providerAdapterFor(m.Provider, m.APIMode)
	if !ok {
		return "", nil, nil, errors.New("unsupported speed test protocol")
	}
	protocol := "chat"
	if m.Provider == MonitorProviderOpenAI && mode == MonitorAPIModeResponses {
		protocol = "responses"
	} else if m.Provider == MonitorProviderAnthropic || m.Provider == MonitorProviderGemini {
		protocol = m.Provider
	}
	body := map[string]any{"model": model, "stream": true, "max_tokens": monitorSpeedMaxTokens,
		"messages": []map[string]string{{"role": "user", "content": monitorSpeedPrompt}}}
	switch protocol {
	case "responses":
		body = map[string]any{"model": model, "stream": true, "store": false, "max_output_tokens": monitorSpeedMaxTokens,
			"instructions": "Complete this short text generation speed check without tools.", "input": monitorSpeedPrompt}
	case "gemini":
		body = map[string]any{"contents": []map[string]any{{"role": "user", "parts": []map[string]string{{"text": monitorSpeedPrompt}}}},
			"generationConfig": map[string]any{"maxOutputTokens": monitorSpeedMaxTokens, "candidateCount": 1}}
	case "chat":
		body["stream_options"] = map[string]bool{"include_usage": true}
	}
	if m.BodyOverrideMode != MonitorBodyOverrideModeOff && protocol != "gemini" {
		for _, key := range []string{"reasoning", "reasoning_effort", "service_tier", "temperature", "top_p"} {
			if value, exists := m.BodyOverride[key]; exists {
				body[key] = value
			}
		}
	}
	path := monitorRequestPath(m.Provider, m.Endpoint, adapter, model)
	if protocol == "gemini" {
		path = strings.Replace(path, ":generateContent", ":streamGenerateContent?alt=sse", 1)
	}
	payload, err := json.Marshal(body)
	headers := mergeHeaders(adapter.buildHeaders(m.APIKey), &CheckOptions{ExtraHeaders: m.ExtraHeaders})
	return joinURL(m.Endpoint, path), payload, headers, err
}

func runMonitorSpeedTest(ctx context.Context, m *ChannelMonitor, model string) (*MonitorSpeedSample, error) {
	url, body, headers, err := monitorSpeedRequest(m, model)
	if err != nil {
		return nil, errors.New("cannot build speed test request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid speed test URL")
	}
	req.Header.Set("User-Agent", "GanglAPI-Channel-Speed/1.0")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	start := time.Now()
	// Reuses SSRF-safe DNS/dial validation and the existing bounded HTTP timeout.
	resp, err := monitorHTTPClient.Do(req)
	if err != nil {
		return nil, errors.New("speed test connection failed or timed out")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("speed test upstream HTTP %d", resp.StatusCode)
	}
	if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		return nil, errors.New("speed test requires a streaming response")
	}
	protocol := "chat"
	if m.Provider == MonitorProviderOpenAI && defaultAPIMode(m.APIMode) == MonitorAPIModeResponses {
		protocol = "responses"
	} else if m.Provider == MonitorProviderAnthropic || m.Provider == MonitorProviderGemini {
		protocol = m.Provider
	}
	return readMonitorSpeedStream(resp.Body, protocol, start, time.Now)
}

type monitorSpeedStream struct {
	protocol               string
	firstText, lastText    time.Time
	textEvents             int
	outputTokens           int64
	reasoningTokens        int64
	hasUsage, hasReasoning bool
	sawReasoning           bool
	finished, ended        bool
}

func (s *monitorSpeedStream) text(text string, now time.Time) {
	if text == "" {
		return
	}
	if s.firstText.IsZero() {
		s.firstText = now
	}
	s.lastText = now
	s.textEvents++
}

func (s *monitorSpeedStream) usage(output, reasoning gjson.Result) error {
	if !output.Exists() {
		return nil
	}
	if output.Type != gjson.Number || output.Int() < 0 || float64(output.Int()) != output.Float() {
		return errors.New("invalid output token usage")
	}
	s.outputTokens, s.hasUsage = output.Int(), true
	if reasoning.Exists() {
		if reasoning.Type != gjson.Number || reasoning.Int() < 0 || float64(reasoning.Int()) != reasoning.Float() || reasoning.Int() > output.Int() {
			return errors.New("invalid reasoning token usage")
		}
		s.reasoningTokens, s.hasReasoning = reasoning.Int(), true
	}
	return nil
}

func (s *monitorSpeedStream) event(event, data string, now time.Time) error {
	if data == "[DONE]" {
		s.ended = true
		return nil
	}
	if !gjson.Valid(data) {
		return errors.New("invalid speed test stream event")
	}
	j := gjson.Parse(data)
	if kind := j.Get("type").String(); kind != "" {
		event = kind
	}
	if event == "error" || event == "response.failed" || event == "response.incomplete" || j.Get("error").IsObject() || j.Get("response.error").IsObject() {
		return errors.New("upstream reported a failed speed test stream")
	}
	switch s.protocol {
	case "responses":
		return s.responsesEvent(event, j, now)
	case "anthropic":
		return s.anthropicEvent(event, j, now)
	case "gemini":
		return s.geminiEvent(j, now)
	default:
		return s.chatEvent(j, now)
	}
}

func (s *monitorSpeedStream) responsesEvent(event string, j gjson.Result, now time.Time) error {
	switch event {
	case "response.output_text.delta":
		s.text(j.Get("delta").String(), now)
	case "response.refusal.delta":
		return errors.New("speed test was refused")
	case "response.output_item.added":
		kind := j.Get("item.type").String()
		if kind == "reasoning" {
			s.sawReasoning = true
		} else if kind != "message" {
			return errors.New("speed test returned non-text output")
		}
	case "response.completed":
		if j.Get("response.status").String() != "completed" {
			return errors.New("speed test did not complete")
		}
		for _, item := range j.Get("response.output").Array() {
			switch item.Get("type").String() {
			case "reasoning":
				s.sawReasoning = true
			case "message":
			default:
				return errors.New("speed test returned non-text output")
			}
		}
		s.finished, s.ended = true, true
		return s.usage(j.Get("response.usage.output_tokens"), j.Get("response.usage.output_tokens_details.reasoning_tokens"))
	}
	return nil
}

func (s *monitorSpeedStream) chatEvent(j gjson.Result, now time.Time) error {
	choices := j.Get("choices").Array()
	if len(choices) > 1 {
		return errors.New("speed test returned multiple candidates")
	}
	if len(choices) == 1 {
		c := choices[0]
		if c.Get("delta.tool_calls").Exists() || c.Get("delta.function_call").Exists() || c.Get("delta.refusal").String() != "" {
			return errors.New("speed test returned non-text output")
		}
		if c.Get("delta.reasoning_content").String() != "" || c.Get("delta.reasoning").String() != "" {
			s.sawReasoning = true
		}
		s.text(c.Get("delta.content").String(), now)
		if reason := c.Get("finish_reason"); reason.Exists() && reason.Type != gjson.Null {
			if reason.String() != "stop" {
				return errors.New("speed test output was incomplete")
			}
			s.finished = true
		}
	}
	return s.usage(j.Get("usage.completion_tokens"), j.Get("usage.completion_tokens_details.reasoning_tokens"))
}

func (s *monitorSpeedStream) anthropicEvent(event string, j gjson.Result, now time.Time) error {
	switch event {
	case "content_block_start":
		kind := j.Get("content_block.type").String()
		switch kind {
		case "thinking", "redacted_thinking":
			s.sawReasoning = true
		case "text":
			s.text(j.Get("content_block.text").String(), now)
		default:
			return errors.New("speed test returned non-text output")
		}
	case "content_block_delta":
		if j.Get("delta.type").String() == "text_delta" {
			s.text(j.Get("delta.text").String(), now)
		} else if j.Get("delta.type").String() == "thinking_delta" {
			s.sawReasoning = true
		}
	case "message_delta":
		if reason := j.Get("delta.stop_reason"); reason.Exists() && reason.Type != gjson.Null {
			if reason.String() != "end_turn" {
				return errors.New("speed test output was incomplete")
			}
			s.finished = true
		}
		return s.usage(j.Get("usage.output_tokens"), gjson.Result{})
	case "message_stop":
		s.ended = true
	}
	return nil
}

func (s *monitorSpeedStream) geminiEvent(j gjson.Result, now time.Time) error {
	if j.Get("promptFeedback.blockReason").Exists() {
		return errors.New("speed test was blocked")
	}
	candidates := j.Get("candidates").Array()
	if len(candidates) > 1 {
		return errors.New("speed test returned multiple candidates")
	}
	if len(candidates) == 1 {
		c := candidates[0]
		for _, part := range c.Get("content.parts").Array() {
			if part.Get("functionCall").Exists() || part.Get("inlineData").Exists() {
				return errors.New("speed test returned non-text output")
			}
			if !part.Get("thought").Bool() {
				s.text(part.Get("text").String(), now)
			}
		}
		if reason := c.Get("finishReason").String(); reason != "" {
			if reason != "STOP" {
				return errors.New("speed test output was incomplete")
			}
			s.finished, s.ended = true, true
		}
	}
	// Gemini exposes thoughtsTokenCount separately from candidatesTokenCount.
	return s.usage(j.Get("usageMetadata.candidatesTokenCount"), gjson.Result{})
}

func readMonitorSpeedStream(reader io.Reader, protocol string, start time.Time, now func() time.Time) (*MonitorSpeedSample, error) {
	limited := &io.LimitedReader{R: reader, N: monitorResponseMaxBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 4096), 256*1024)
	state := monitorSpeedStream{protocol: protocol}
	var data []string
	var event string
	flush := func() error {
		if len(data) == 0 {
			return nil
		}
		err := state.event(event, strings.Join(data, "\n"), now())
		data, event = nil, ""
		return err
	}
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case line == "":
			if err := flush(); err != nil {
				return nil, err
			}
			// Responses/Anthropic terminate explicitly. Do not include idle time
			// after their final event or wait for a keep-alive connection to close.
			if state.ended && (protocol == "responses" || protocol == "anthropic" || protocol == "chat") {
				return state.sample(start, now())
			}
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
	}
	if scanner.Err() != nil || limited.N == 0 {
		return nil, errors.New("speed test stream interrupted or too large")
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return state.sample(start, now())
}

func (s *monitorSpeedStream) sample(start, measuredAt time.Time) (*MonitorSpeedSample, error) {
	if !s.finished || !s.ended || !s.hasUsage || (s.sawReasoning && !s.hasReasoning) {
		return nil, errors.New("speed sample lacks complete text usage")
	}
	count := s.outputTokens - s.reasoningTokens
	duration := s.lastText.Sub(s.firstText)
	if count < monitorSpeedMinTokens || s.textEvents < 2 || duration < monitorSpeedMinDuration {
		return nil, errors.New("speed sample too short or buffered to measure")
	}
	return &MonitorSpeedSample{TokensPerSecond: float64(count) / duration.Seconds(), OutputTokens: count,
		GenerationMS: duration.Milliseconds(), FirstTextMS: s.firstText.Sub(start).Milliseconds(), MeasuredAt: measuredAt}, nil
}
