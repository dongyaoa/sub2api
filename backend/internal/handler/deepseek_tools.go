package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// DeepSeekTool binds a registered tool path to its fixed billing model. The
// supplier's request body may contain a model of its own or a multipart upload.
func (h *OpenAIGatewayHandler) DeepSeekTool(tool string) gin.HandlerFunc {
	return func(c *gin.Context) { h.serveDeepSeekTool(c, tool) }
}

func (h *OpenAIGatewayHandler) serveDeepSeekTool(c *gin.Context, tool string) {
	streamStarted := false
	setOpenAIClientTransportHTTP(c)
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return
	}
	if apiKey.Group == nil || apiKey.GroupID == nil {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "An API key group is required")
		return
	}
	model := service.DeepSeekToolModel(tool)
	ensureCompositeTargetPlatform(c, apiKey, model)
	platform := effectiveAPIKeyPlatform(c, apiKey)
	pool := compositePoolAttemptPolicyApplies(c, apiKey)
	if platform != service.PlatformDeepseek && platform != service.PlatformOpenAI &&
		!(pool && compositeTargetPlatformAllowed(c, apiKey, model, service.PlatformDeepseek, service.PlatformOpenAI)) {
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalFeatureGate)
		h.errorResponse(c, http.StatusNotFound, "not_found_error", "DeepSeek tools require a DeepSeek or OpenAI-compatible API key upstream")
		return
	}
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		h.errorResponse(c, http.StatusInternalServerError, "api_error", "User context not found")
		return
	}
	reqLog := requestLogger(c, "handler.deepseek_tools", zap.String("model", model), zap.Int64("api_key_id", apiKey.ID))
	if !h.ensureResponsesDependencies(c, reqLog) {
		return
	}
	setOpsRequestContext(c, model, false)
	setOpsEndpointContext(c, "", int16(service.RequestTypeSync))
	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if !handleRequestBodyReadError(c, reqLog, err) {
			status, message := requestBodyReadFailure(reqLog, c.Request, err)
			h.errorResponse(c, status, "invalid_request_error", message)
		}
		return
	}
	contentType := c.GetHeader("Content-Type")
	if status, message := validateDeepSeekToolRequest(tool, contentType, body); status != 0 {
		h.errorResponse(c, status, "invalid_request_error", message)
		return
	}
	if decision := h.checkSecurityAudit(c, reqLog, apiKey, subject, service.ContentModerationProtocolOpenAIChat, model, deepSeekToolAuditBody(tool, body)); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return
	}

	userRelease, acquired := h.acquireOpenAIUserSlot(c, subject.UserID, subject.Concurrency, false, &streamStarted, reqLog, openAISlotReleaseOnReturn)
	if !acquired {
		return
	}
	if userRelease != nil {
		defer userRelease()
	}
	// Tool units have their own rates, outside the token-based profit gate.
	pricingCtx, pricingAt := h.gatewayService.WithOpenAIRequestPricingContext(service.WithOpenAIProfitControlSuppressed(c.Request.Context()), apiKey.GroupID)
	c.Request = c.Request.WithContext(pricingCtx)
	subscription, _ := middleware.GetSubscriptionFromContext(c)
	billingError := func(err error) {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
	}
	quotaPlatform := service.QuotaPlatform(pricingCtx, apiKey)
	if err := h.billingCacheService.CheckBillingEligibility(pricingCtx, apiKey.User, apiKey, apiKey.Group, subscription, quotaPlatform); err != nil {
		billingError(err)
		return
	}

	estimate := service.DeepSeekToolInflightEstimate(tool, body)
	selectionCtx := pricingCtx
	var mapping service.ChannelMappingResult
	if !pool {
		mapping, _ = h.gatewayService.ResolveChannelMappingAndRestrict(pricingCtx, apiKey.GroupID, model)
	}
	var denials compositePoolPlatformDenials
	var lastPolicyFailure compositePoolAttemptPolicyFailure
	failed := make(map[int64]struct{})
	switches := 0
	var last *service.UpstreamFailoverError
	for !failoverClientGone(c) {
		selection, _, selectErr := h.gatewayService.SelectAccountWithSchedulerForCapability(selectionCtx, apiKey.GroupID, "", "", model, failed,
			service.OpenAIUpstreamTransportHTTPSSE, service.OpenAIEndpointCapabilityDeepSeekTools, false, false, false, platform)
		if selectErr != nil || selection == nil || selection.Account == nil {
			if last != nil {
				h.handleFailoverExhausted(c, last, false)
			} else if lastPolicyFailure.denied() {
				respondCompositePoolAttemptPolicyFailure(c, lastPolicyFailure, h.errorResponse)
			} else if !failoverClientGone(c) {
				markOpsRoutingCapacityLimitedIfNoAvailable(c, selectErr)
				h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "No available API key accounts for this DeepSeek tool")
			}
			return
		}
		account := selection.Account
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), h.openAISecurityAuditError) {
			return
		}
		attempt := compositePoolAttemptPolicy{AttemptCtx: pricingCtx, Mapping: mapping}
		if pool {
			attempt = evaluateCompositePoolAttemptPolicy(pricingCtx, h.billingCacheService, h.gatewayService, apiKey, subscription, account, model, false)
			if attempt.Failure.denied() {
				releaseCompositePoolSelection(selection)
				lastPolicyFailure = attempt.Failure
				if attempt.Failure.deniesPlatform() {
					denials.deny(account.Platform)
				}
				failed[account.ID] = struct{}{}
				retryCtx, ok := compositePoolSelectionRetryContext(pricingCtx, &denials)
				if !ok {
					respondCompositePoolAttemptPolicyFailure(c, attempt.Failure, h.errorResponse)
					return
				}
				selectionCtx = retryCtx
				continue
			}
		}
		setOpsSelectedAccount(c, account.ID, account.Platform)
		accountRelease, slotResult := h.acquireOpenAIAccountSlotWithReleasePolicy(c, apiKey.GroupID, "", selection, false, &streamStarted, reqLog, nil, openAISlotReleaseOnReturn)
		if slotResult != openAISlotAcquireOK {
			return
		}
		// The selected platform scopes both reservation and settlement. Release
		// a failed attempt's reservation before trying another account.
		result, forwardErr := func() (*service.OpenAIForwardResult, error) {
			if accountRelease != nil {
				defer accountRelease()
			}
			ctx, release, reserveErr := reserveInflightBalanceCtx(attempt.AttemptCtx, h.billingCacheService, h.gatewayService, apiKey, subscription, estimate)
			if reserveErr != nil {
				billingError(reserveErr)
				return nil, nil
			}
			defer release()
			started := time.Now()
			result, err := h.gatewayService.ForwardDeepSeekTool(ctx, c, account, tool, body)
			service.SetOpsLatencyMs(c, service.OpsResponseLatencyMsKey, time.Since(started).Milliseconds())
			if result == nil {
				return nil, err
			}
			// The upstream completed the billable operation, including when its
			// final response could not be delivered to a disconnected client.
			input := &service.OpenAIRecordUsageInput{
				Result: result, APIKey: apiKey, User: apiKey.User, Account: account, Subscription: subscription,
				InboundEndpoint: GetInboundEndpoint(c), UpstreamEndpoint: result.UpstreamEndpoint,
				UserAgent: c.GetHeader("User-Agent"), IPAddress: ip.GetClientIP(c), APIKeyService: h.apiKeyService,
				QuotaPlatform: service.QuotaPlatform(ctx, apiKey), SessionID: service.ExtractClientSessionID(c), RequestPayloadHash: service.HashUsageRequestPayload(body),
				ChannelUsageFields: attempt.Mapping.ToUsageFields(model, result.UpstreamModel), PricingAt: pricingAt,
			}
			h.submitMandatoryUsageRecordTask(ctx, func(taskCtx context.Context) {
				if err := h.gatewayService.RecordUsage(taskCtx, input); err != nil {
					reqLog.Error("deepseek_tools.record_usage_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				}
			})
			return result, err
		}()
		if result != nil {
			h.gatewayService.ReportOpenAIAccountScheduleResult(account, model, true, nil)
			return
		}
		if forwardErr == nil {
			return
		}
		h.gatewayService.ReportOpenAIAccountScheduleResult(account, model, false, nil, forwardErr)
		if errors.Is(forwardErr, service.ErrDeepSeekToolStreamInterrupted) && c.Writer.Written() {
			// HTTP headers already reached the client. net/http must close the
			// incomplete stream without a terminating chunk or a new JSON body.
			panic(http.ErrAbortHandler)
		}
		if c.Writer.Written() || failoverClientGone(c) {
			return
		}
		if !errors.As(forwardErr, &last) {
			reqLog.Warn("deepseek_tools.forward_failed", zap.Int64("account_id", account.ID), zap.Error(forwardErr))
			h.errorResponse(c, http.StatusBadGateway, "upstream_error", "DeepSeek tool request failed")
			return
		}
		if !last.ShouldRetryNextAccount() || switches >= h.maxAccountSwitches {
			h.handleFailoverExhausted(c, last, false)
			return
		}
		failed[account.ID] = struct{}{}
		switches++
		h.gatewayService.RecordOpenAIAccountSwitch()
	}
}

func validateDeepSeekToolRequest(tool, contentType string, body []byte) (int, string) {
	if tool == "asr" || tool == "ocr" {
		return validateDeepSeekUpload(tool, contentType, body)
	}
	if tool == "tts" && len(body) > 64<<10 {
		return http.StatusRequestEntityTooLarge, "TTS JSON body exceeds 64 KiB"
	}
	if !gjson.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return http.StatusBadRequest, "A JSON object is required"
	}
	switch tool {
	case "search":
		query := gjson.GetBytes(body, "query")
		if query.Type != gjson.String || strings.TrimSpace(query.Str) == "" || utf8.RuneCountInString(query.Str) > 128 {
			return http.StatusBadRequest, "query must contain 1 to 128 Unicode characters"
		}
	case "fetch":
		raw := gjson.GetBytes(body, "url")
		link, err := url.Parse(raw.Str)
		if raw.Type != gjson.String || utf8.RuneCountInString(raw.Str) > 8192 || err != nil || link.Hostname() == "" || link.User != nil || (link.Scheme != "http" && link.Scheme != "https") {
			return http.StatusBadRequest, "url must be an HTTP or HTTPS URL without credentials, at most 8192 characters"
		}
	case "tts":
		text := gjson.GetBytes(body, "text")
		if text.Type != gjson.String || strings.TrimSpace(text.Str) == "" || service.DeepSeekToolTTSCharacters(text.Str) > 10_000 {
			return http.StatusBadRequest, "text must contain speakable text and at most 10000 billable characters"
		}
	default:
		return http.StatusNotFound, "Unknown DeepSeek tool"
	}
	return 0, ""
}

func validateDeepSeekUpload(tool, contentType string, body []byte) (int, string) {
	media, params, err := mime.ParseMediaType(contentType)
	if err != nil || media != "multipart/form-data" || params["boundary"] == "" {
		return http.StatusBadRequest, "A multipart/form-data upload is required"
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	fileLimit := int64(8 << 20)
	if tool == "ocr" {
		fileLimit = 100 << 20
	}
	var file, purpose bool
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return http.StatusBadRequest, "Invalid multipart upload"
		}
		switch part.FormName() {
		case "file":
			if file || part.FileName() == "" {
				return http.StatusBadRequest, "Provide a single file upload"
			}
			n, err := io.Copy(io.Discard, io.LimitReader(part, fileLimit+1))
			if err != nil || n == 0 {
				return http.StatusBadRequest, "Invalid or empty file"
			}
			if n > fileLimit {
				return http.StatusRequestEntityTooLarge, "File exceeds the tool upload limit"
			}
			file = true
		case "purpose":
			if tool != "ocr" {
				continue
			}
			value, err := io.ReadAll(io.LimitReader(part, 32))
			if purpose || part.FileName() != "" || err != nil || (string(value) != "text_recognition" && string(value) != "rich_layout_recognition") {
				return http.StatusBadRequest, "Invalid OCR purpose"
			}
			purpose = true
		default:
			if tool == "ocr" {
				return http.StatusBadRequest, "OCR accepts only file and purpose"
			}
		}
	}
	if !file || (tool == "ocr" && !purpose) {
		return http.StatusBadRequest, "Missing required upload fields"
	}
	return 0, ""
}

// Adapt the tool's text fields to the existing chat moderation extractor.
func deepSeekToolAuditBody(tool string, body []byte) []byte {
	var fields []string
	switch tool {
	case "search":
		fields = []string{"query", "ori_question"}
	case "fetch":
		fields = []string{"url"}
	case "tts":
		fields = []string{"text"}
	default:
		return nil
	}
	var text []string
	for _, v := range gjson.GetManyBytes(body, fields...) {
		if v.Type == gjson.String {
			text = append(text, v.Str)
		}
	}
	payload, _ := json.Marshal(gin.H{"messages": []gin.H{{"role": "user", "content": strings.Join(text, "\n")}}})
	return payload
}
