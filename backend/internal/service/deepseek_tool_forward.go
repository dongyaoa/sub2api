package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// SupportsDeepSeekToolAccount keeps OAuth accounts and the native OpenAI API
// out of this provider-specific route. Older relay accounts only declare chat.
func SupportsDeepSeekToolAccount(a *Account) bool {
	if a == nil || (a.Type != AccountTypeAPIKey && a.Type != AccountTypeUpstream) || strings.TrimSpace(a.GetCredential("api_key")) == "" {
		return false
	}
	switch a.Platform {
	case PlatformDeepseek:
	case PlatformOpenAI:
		base := strings.TrimSpace(a.GetCredential("base_url"))
		if base == "" || isOfficialOpenAIModelsBaseURL(base) {
			return false
		}
	default:
		return false
	}
	const capability = string(OpenAIEndpointCapabilityDeepSeekTools)
	switch flags := a.Credentials[openAIEndpointCapabilitiesCredentialKey].(type) {
	case map[string]any:
		if raw, ok := flags[capability]; ok {
			on, _ := raw.(bool)
			return on
		}
	case map[string]bool:
		if on, ok := flags[capability]; ok {
			return on
		}
	}
	configured, restricted := a.openAIEndpointCapabilitySet()
	return !restricted || configured[capability] || configured[string(OpenAIEndpointCapabilityChatCompletions)]
}

// A credential can store the chat endpoint itself, or a protocol-specific
// /anthropic prefix. Keep the relay host and deployment prefix in both cases.
func (s *OpenAIGatewayService) deepSeekToolURL(account *Account, endpoint string) (string, error) {
	base, err := s.validateUpstreamBaseURL(account.GetOpenAIBaseURL())
	if err != nil {
		return "", err
	}
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{"/chat/completions", "/responses", "/messages"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	if account.Platform == PlatformDeepseek && account.IsAnthropicProtocol() {
		path = strings.TrimSuffix(strings.TrimSuffix(path, "/anthropic/v1"), "/anthropic")
	}
	u.Path, u.RawPath = path, ""
	return buildOpenAIEndpointURL(u.String(), endpoint), nil
}

// ForwardDeepSeekTool returns a billable result only after receiving a complete,
// metered success. A subsequent client write error must not discard that result.
func (s *OpenAIGatewayService) ForwardDeepSeekTool(ctx context.Context, c *gin.Context, account *Account, tool string, body []byte) (result *OpenAIForwardResult, forwardErr error) {
	if s == nil || c == nil || c.Request == nil || !SupportsDeepSeekToolAccount(account) {
		return nil, errors.New("DeepSeek tools require a supported API key account")
	}
	switch tool {
	case "search", "fetch", "ocr", "tts", "asr":
	default:
		return nil, errors.New("unknown DeepSeek tool")
	}
	if ctx == nil {
		ctx = c.Request.Context()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	model, endpoint := "deepseek-tools-"+tool, "/v1/tools/"+tool
	finish := beginAccountRecentRequest(ctx, c, s.cache, account, model)
	defer func() { finish(result != nil, forwardErr) }()
	target, err := s.deepSeekToolURL(account, endpoint)
	if err != nil {
		return nil, err
	}
	SetOpsUpstreamModel(c, model)
	SetActualOpenAIUpstreamEndpoint(c, endpoint)
	started := time.Now()
	upstreamCtx := ctx
	if tool == "ocr" {
		var release context.CancelFunc
		upstreamCtx, release = detachUpstreamContext(ctx, 180*time.Second)
		defer release()
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamProfile(upstreamCtx, HTTPUpstreamProfileOpenAI), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	contentType := c.GetHeader("Content-Type")
	if contentType == "" {
		contentType = "application/json"
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(account.GetCredential("api_key")))
	if accept := c.GetHeader("Accept"); accept != "" {
		req.Header.Set("Accept", accept)
	}
	if ua := account.GetOpenAIUserAgent(); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.doOpenAIUpstream(req, proxy, account)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(started).Milliseconds())
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	if resp == nil || resp.Body == nil {
		return nil, errors.New("empty DeepSeek tool upstream response")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		raw, msg := s.readOpenAIUpstreamError(resp)
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
			// A relay without this endpoint can still serve other model traffic.
			appendOpsUpstreamHTTPError(c, account, resp, msg)
			return nil, &UpstreamFailoverError{
				StatusCode: resp.StatusCode, ResponseBody: raw, ResponseHeaders: resp.Header.Clone(),
				Stage: GatewayFailureStageRequestCompatibility, Reason: "deepseek_tool_endpoint_unsupported",
			}
		}
		if fail := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, raw, msg, model); fail != nil {
			return nil, fail
		}
		return s.handleCompatErrorResponse(resp, c, account, writeChatCompletionsError, model)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, rejectDeepSeekToolResponse(c, account, resp, "Unexpected upstream tool response status")
	}
	result = &OpenAIForwardResult{
		RequestID: "deepseek_tool:" + uuid.NewString(), UpstreamHeaders: resp.Header.Clone(),
		Model: model, BillingModel: model, UpstreamModel: model, UpstreamEndpoint: endpoint,
		DeepSeekToolUsage: &DeepSeekToolUsage{Tool: tool},
	}
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if tool == "tts" && (strings.HasPrefix(media, "audio/") || media == "application/octet-stream") {
		chars := DeepSeekToolTTSCharacters(gjson.GetBytes(body, "text").String())
		if chars == 0 || chars > 10000 {
			return nil, rejectDeepSeekToolResponse(c, account, resp, "Invalid TTS text for billing")
		}
		if err := s.streamDeepSeekAudio(ctx, c, resp); err != nil {
			return nil, err
		}
		result.DeepSeekToolUsage.Units = float64(chars)
		result.Duration = time.Since(started)
		result.Stream = true
		return result, nil
	}
	var reader io.Reader = resp.Body
	keepalive := &deepSeekOCRKeepalive{c: c, resp: resp, filter: s.responseHeaderFilter}
	if tool == "ocr" {
		reader = io.TeeReader(reader, keepalive)
	}
	data, err := ReadUpstreamResponseBody(reader, s.cfg, c, func(c *gin.Context) {
		if !c.Writer.Written() {
			openAITooLargeError(c)
		}
	})
	if err != nil {
		if keepalive.sent > 0 {
			return nil, fmt.Errorf("%w: %w", ErrDeepSeekToolStreamInterrupted, err)
		}
		return nil, fmt.Errorf("read DeepSeek tool response: %w", err)
	}
	if len(data) == 0 ||
		(resp.ContentLength > 0 && int64(len(data)) != resp.ContentLength) ||
		!gjson.ValidBytes(data) || !gjson.ParseBytes(data).IsObject() {
		return nil, rejectDeepSeekToolResponse(c, account, resp, "Invalid or incomplete upstream tool response")
	}
	result.Duration = time.Since(started)
	if providerErr := gjson.GetBytes(data, "error"); providerErr.Type == gjson.JSON || providerErr.Type == gjson.True || (providerErr.Type == gjson.String && providerErr.Str != "") {
		result = nil
	} else {
		units, ok := deepSeekToolBilledUnits(tool, data)
		if !ok {
			return nil, rejectDeepSeekToolResponse(c, account, resp, "Upstream tool response lacks the usage needed for billing")
		}
		result.DeepSeekToolUsage.Units = units
	}
	err = ctx.Err()
	if err == nil {
		err = keepalive.finish(data)
	}
	if result != nil && err != nil {
		result.ClientDisconnect = true
	}
	return result, err
}

func DeepSeekToolTTSCharacters(text string) int {
	n := 0
	for _, r := range text {
		n++
		if unicode.Is(unicode.Han, r) {
			n++
		}
	}
	return n
}

// The page count and audio length do not exist until recognition completes.
// Reserve the documented upper bound, then settle only provider-confirmed units.
func DeepSeekToolInflightEstimate(tool string, body []byte) InflightEstimateRequest {
	units := 1
	switch tool {
	case "asr":
		units = 120
	case "ocr":
		units = 1000
	case "tts":
		units = DeepSeekToolTTSCharacters(gjson.GetBytes(body, "text").String())
	}
	return InflightEstimateRequest{Model: "deepseek-tools-" + tool, Kind: InflightEstimateDeepSeekTool,
		DeepSeekToolUsage: &DeepSeekToolUsage{Tool: tool, Units: float64(units)}}
}

func deepSeekToolBilledUnits(tool string, data []byte) (float64, bool) {
	switch tool {
	case "search":
		results := gjson.GetBytes(data, "results")
		if !results.IsArray() {
			return 0, false
		}
		if gjson.GetBytes(data, "results.#").Int() != 0 {
			return 1, true
		}
	case "fetch":
		content := gjson.GetBytes(data, "content")
		if content.Type != gjson.String {
			return 0, false
		}
		if strings.TrimSpace(content.Str) != "" {
			return 1, true
		}
	case "ocr":
		count := gjson.GetBytes(data, "page_count")
		return count.Num, count.Type == gjson.Number && count.Num >= 0 && count.Num <= 1000 && count.Num == math.Trunc(count.Num)
	case "asr":
		ms := gjson.GetBytes(data, "duration_ms")
		if ms.Type != gjson.Number || ms.Num < 0 || ms.Num > 120000 || ms.Num != math.Trunc(ms.Num) {
			return 0, false
		}
		return math.Max(1, math.Ceil(ms.Num/1000)), true
	default:
		return 0, false
	}
	return 0, true
}

// Only required tool endpoints can bypass DeepSeek's built-in chat-model list.
// A configured account model allowlist still applies to the synthetic billing IDs.
func supportsOpenAIScheduledRequestModel(account *Account, model string, compact bool, capability OpenAIEndpointCapability) bool {
	if capability == OpenAIEndpointCapabilityDeepSeekTools && account.Platform == PlatformDeepseek && len(account.GetModelMapping()) == 0 {
		switch model {
		case "deepseek-tools-search", "deepseek-tools-fetch", "deepseek-tools-ocr", "deepseek-tools-asr", "deepseek-tools-tts":
			return true
		}
	}
	return supportsOpenAIRequestModel(account, model, compact)
}

func rejectDeepSeekToolResponse(c *gin.Context, account *Account, resp *http.Response, message string) error {
	setOpsUpstreamError(c, resp.StatusCode, message, "")
	appendOpsUpstreamHTTPError(c, account, resp, message)
	if c.Writer.Written() {
		return fmt.Errorf("%w: %s", ErrDeepSeekToolStreamInterrupted, message)
	}
	writeChatCompletionsError(c, http.StatusBadGateway, "upstream_error", message)
	return errors.New(message)
}
