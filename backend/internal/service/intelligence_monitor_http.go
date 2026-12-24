package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

func (s *IntelligenceMonitorService) clientAndEndpoint(run *IntelligenceMonitorRun) (*http.Client, string) {
	if run.SourceType == "local_group" {
		return s.localClient, s.localEndpoint
	}
	return s.externalClient, run.SourceEndpoint
}
func (s *IntelligenceMonitorService) generate(ctx context.Context, run *IntelligenceMonitorRun, key string) (*int, string, string) {
	prompt, maxOutputTokens, validTest := intelligenceTestRequestDefinition(run)
	if !validTest {
		return nil, "", "unsupported intelligence test"
	}
	effort, err := NormalizeIntelligenceReasoningEffort(run.ReasoningEffort)
	if err != nil {
		return nil, "", "unsupported monitoring reasoning effort"
	}
	completed := false
	if run != nil && run.SourceType == "local_group" {
		var trace *intelligenceExecutionTrace
		ctx, trace = newIntelligenceExecutionTrace(ctx)
		if err := trace.configurePrompts(run, prompt); err != nil {
			return nil, "", "invalid channel artwork prompt configuration"
		}
		defer func() {
			run.SourceSnapshot = trace.sourceSnapshot(run.SourceSnapshot, completed)
			if applied := trace.appliedPrompt(); applied != "" {
				run.Prompt = applied
			}
		}()
	}
	run.Model = intelligenceMonitorModel(run.Model)
	if err := validateIntelligenceMonitorModel(run.Model); err != nil {
		return nil, "", "unsupported intelligence model"
	}
	if run.APIMode == IntelligenceMonitorAPIModeMessages || intelligenceMonitorModelProvider(run.Model) == MonitorProviderAnthropic {
		if err := ValidateIntelligenceMonitorProtocol(run.Model, run.APIMode, run.SourceType); err != nil {
			return nil, "", "model and generation protocol are incompatible"
		}
	}
	client, endpoint := s.clientAndEndpoint(run)
	if run.SourceType == "upstream" {
		routeCtx, routeClient, err := s.upstreamGenerationRoute(ctx, run, key)
		if err != nil {
			return nil, "", upstreamProxyErrorCode(err)
		}
		ctx = routeCtx
		if routeClient != nil {
			defer routeClient.CloseIdleConnections()
			client = routeClient
		}
	}
	if run.SourceType != "local_group" {
		if err := validateUpstreamRequestEndpoint(ctx, endpoint); err != nil {
			return nil, "", "upstream endpoint is unavailable or rejected by the public HTTP/HTTPS policy"
		}
	}
	path := "/v1/responses"
	// Stream every generation, including loopback requests forwarded to remote
	// accounts, so upstream proxies can receive data during long generations.
	// The authenticated local permit preserves the monitoring deadline.
	payload := map[string]any{"model": run.Model, "input": prompt, "reasoning": map[string]string{"effort": effort}, "stream": true, "max_output_tokens": maxOutputTokens}
	switch run.APIMode {
	case MonitorAPIModeChatCompletions:
		path = "/v1/chat/completions"
		payload = map[string]any{"model": run.Model, "messages": []map[string]string{{"role": "user", "content": prompt}}, "reasoning_effort": effort, "stream": true, "max_completion_tokens": maxOutputTokens}
	case IntelligenceMonitorAPIModeMessages:
		path = "/v1/messages"
		payload = map[string]any{
			"model": run.Model, "messages": []map[string]string{{"role": "user", "content": prompt}},
			"max_tokens": maxOutputTokens, "stream": true,
			"thinking": map[string]string{"type": "adaptive"}, "output_config": map[string]string{"effort": effort},
		}
		if run.TestKind != IntelligenceMonitorTestFingerprint {
			payload["system"] = "Return your artwork as one complete, self-contained HTML document (inline SVG, styles and animation), or a complete animated SVG. Use inline assets only and include the closing tag."
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, "", "failed to build the generation request"
	}
	requestURL := joinURL(endpoint, path)
	if run.APIMode == IntelligenceMonitorAPIModeMessages && strings.HasSuffix(strings.TrimRight(endpoint, "/"), path) {
		requestURL = strings.TrimRight(endpoint, "/")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, requestURL, bytes.NewReader(body))
	if err != nil {
		return nil, "", "invalid generation endpoint"
	}
	if run.APIMode == IntelligenceMonitorAPIModeMessages {
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", monitorAnthropicAPIVersion)
	} else {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream, application/json")
	req.Header.Set("User-Agent", "Sub2API-IntelligenceMonitor/1")
	if run.SourceType == "local_group" {
		cleanup, permitErr := AuthorizeIntelligenceLocalRequest(req, intelligenceSnapshotID(run.SourceSnapshot["local_api_key_id"]), key)
		if permitErr != nil {
			return nil, "", "local generation context is unavailable"
		}
		defer cleanup()
	}
	response, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, "", "generation cancelled or exceeded its configured time limit"
		}
		return nil, "", "generation request failed to connect or receive a response"
	}
	defer func() { _ = response.Body.Close() }()
	status := response.StatusCode
	if status < 200 || status >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 16*1024))
		return &status, "", intelligenceGenerationHTTPError(status, response.Header, raw, key)
	}
	waitForChatDone := run.SourceType == "local_group" && run.APIMode == MonitorAPIModeChatCompletions
	text, message := readIntelligenceGenerationBody(response.Body, run.APIMode, response.Header.Get("Content-Type"), key, waitForChatDone)
	if message != "" && ctx.Err() != nil {
		message = "generation cancelled or exceeded its configured time limit"
	}
	// Generated text is retained for comparison, but echoed credentials never are.
	text = strings.ReplaceAll(text, key, "[REDACTED]")
	completed = message == ""
	return &status, text, message
}

func extractIntelligenceModelText(raw []byte, mode string, stream bool) (string, string) {
	contentType := "application/json"
	if stream {
		contentType = "text/event-stream"
	}
	return readIntelligenceGenerationBody(bytes.NewReader(raw), mode, contentType, "", false)
}

func extractIntelligenceJSONText(raw []byte, mode, key string) (string, string) {
	if !gjson.ValidBytes(raw) {
		return "", "generation endpoint did not return valid JSON"
	}
	if value := gjson.GetBytes(raw, "error"); value.Exists() && value.Type != gjson.Null {
		return "", intelligenceGenerationEventError("model generation returned an error", raw, key)
	}
	if mode == IntelligenceMonitorAPIModeMessages {
		return extractIntelligenceAnthropicMessage(gjson.ParseBytes(raw))
	}
	if mode == MonitorAPIModeChatCompletions {
		text := gjson.GetBytes(raw, "choices.0.message.content").String()
		finish := gjson.GetBytes(raw, "choices.0.finish_reason").String()
		if text == "" {
			return "", "model returned no text"
		}
		if finish != "" && finish != "stop" {
			return text, "model output was truncated or filtered"
		}
		return text, ""
	}
	text := extractOpenAIResponsesText(raw)
	status := gjson.GetBytes(raw, "status").String()
	if status == "incomplete" || status == "failed" || status == "cancelled" {
		return text, intelligenceGenerationEventError("model generation failed or returned an incomplete result", raw, key)
	}
	if text == "" {
		return "", "model returned no text"
	}
	return text, ""
}

func extractIntelligenceHTML(raw string) string {
	// Keep examples separate. Prefer a complete document over any drawing
	// fragment, and a fenced drawing over SVG mentioned in the surrounding text.
	var fencedDrawing, plainDrawing string
	inCode := false
	for part := range strings.SplitSeq(raw, "```") {
		fenced := inCode
		inCode = !inCode
		if fenced {
			split := strings.IndexAny(part, "\n<")
			if split < 0 {
				continue
			}
			if info := strings.Fields(part[:split]); len(info) > 0 {
				switch strings.ToLower(info[0]) {
				case "html", "html5", "htm", "svg", "xml":
				default:
					continue
				}
			}
			part = part[split:]
		}
		artwork, fullDocument := intelligenceArtworkDocument(part)
		if fullDocument {
			return artwork
		}
		if fenced && fencedDrawing == "" {
			fencedDrawing = artwork
		} else if !fenced && plainDrawing == "" {
			plainDrawing = artwork
		}
	}
	if fencedDrawing != "" {
		return fencedDrawing
	}
	return plainDrawing
}

func intelligenceArtworkDocument(raw string) (artwork string, fullDocument bool) {
	text := strings.TrimSpace(raw)
	// Match ASCII markup without changing byte offsets in Unicode artwork.
	lowerMarkup := func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}
	lower := strings.Map(lowerMarkup, text)
	start := strings.Index(lower, "<!doctype html")
	if start < 0 {
		start = strings.Index(lower, "<html")
	}
	if start >= 0 {
		if end := strings.LastIndex(lower, "</html>"); end >= start {
			return strings.TrimSpace(text[start : end+7]), true
		}
		return "", false
	}
	for _, tag := range []string{"svg", "canvas"} {
		start = strings.Index(lower, "<"+tag)
		closing := "</" + tag + ">"
		end := strings.LastIndex(lower, closing)
		if start < 0 || end < start {
			continue
		}
		// Preserve complete markup fragments, including any layout wrappers.
		if !strings.HasPrefix(text, "<") || !strings.HasSuffix(text, ">") {
			start, end = intelligenceArtworkBounds(lower, start, end+len(closing))
			text = text[start:end]
		}
		return "<!doctype html><html><head><meta charset=\"utf-8\"></head><body>" + text + "</body></html>", false
	}
	return "", false
}

// A model may put animation code beside the SVG or canvas. Keep only
// contiguous style/script elements when trimming the surrounding prose.
func intelligenceArtworkBounds(lower string, start, end int) (int, int) {
	tags := []string{"style", "script"}
	for previous := -1; previous != start; {
		previous = start
		before := strings.TrimRight(lower[:start], " \t\r\n")
		for _, tag := range tags {
			if !strings.HasSuffix(before, "</"+tag+">") {
				continue
			}
			if i := strings.LastIndex(before, "<"+tag); i >= 0 {
				start = i
			}
		}
	}
	for previous := -1; previous != end; {
		previous = end
		after := strings.TrimLeft(lower[end:], " \t\r\n")
		for _, tag := range tags {
			if !strings.HasPrefix(after, "<"+tag) {
				continue
			}
			if _, tail, ok := strings.Cut(after, "</"+tag+">"); ok {
				end = len(lower) - len(tail)
			}
		}
	}
	return start, end
}

func (s *IntelligenceMonitorService) fetchLocalBilling(ctx context.Context, run *IntelligenceMonitorRun, key string) *UpstreamRemoteBillingSnapshot {
	now := time.Now()
	groupID := intelligenceSnapshotID(run.SourceSnapshot["group_id"])
	name := run.SourceName
	snapshot := &UpstreamRemoteBillingSnapshot{GroupID: &groupID, GroupName: &name, Source: "local_billing", Status: "error", Stale: true, LastAttemptAt: &now, Error: "local billing information unavailable"}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.localEndpoint+"/v1/sub2api/billing", nil)
	if err != nil {
		return snapshot
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	response, err := s.localClient.Do(req)
	if err != nil {
		return snapshot
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == http.StatusNotFound {
			snapshot.Status = "unsupported"
		}
		snapshot.Error = fmt.Sprintf("local billing endpoint returned HTTP %d", response.StatusCode)
		return snapshot
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 64*1024))
	if err != nil || !gjson.ValidBytes(raw) {
		return snapshot
	}
	parsed, err := parseUpstreamRemoteBilling(raw, "local_billing")
	if err != nil {
		return snapshot
	}
	parsed.GroupID = &groupID
	parsed.GroupName = &name
	parsed.SyncedAt = &now
	parsed.LastAttemptAt = &now
	return parsed
}
