package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openaivideo"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// The upstream Sub2API owns the entire video_read loop. Avoid the ordinary
// Responses fallback/retry paths: once submitted, replay can double-bill.
func (s *OpenAIGatewayService) forwardOpenAIAPIKeyVideoRead(ctx context.Context, c *gin.Context, account *Account, body []byte) (*OpenAIForwardResult, error) {
	start := time.Now()
	beginUpstreamResponseModelObservation(c)
	ClearActualOpenAIUpstreamEndpoint(c)
	SetActualOpenAIUpstreamEndpoint(c, openAIResponsesUpstreamEndpoint)
	requested := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if !account.IsOpenAIVideoReadForwardEnabled() || requested == "" ||
		s.resolveUpstreamProtocolFor(ctx, account, APIProtocolResponses, upstreamRoutingModel(account, body, "")) != APIProtocolResponses {
		return nil, s.writeOpenAIVideoLocalError(c, http.StatusUnprocessableEntity, "invalid_request_error", openaivideo.ErrUnsupported.Error(), openaivideo.ErrUnsupported)
	}
	billing, model := resolveOpenAIForwardMappedModels(account, requested, false)
	if isCodexSparkModel(model) {
		return nil, s.writeOpenAIVideoLocalError(c, 400, "invalid_request_error", "model does not support video_read", openaivideo.ErrUnsupported)
	}
	SetOpsUpstreamModel(c, model)
	endpoint, err := s.openAIAPIKeyVideoResponsesURL(account)
	key := strings.TrimSpace(account.GetOpenAIApiKey())
	if err != nil || key == "" || strings.ContainsAny(key, "\r\n") || s.httpUpstream == nil {
		return nil, s.writeOpenAIVideoLocalError(c, 502, "upstream_error", "Video upstream is not configured", err)
	}
	if r := s.detectCodexClientRestriction(c, account, body); r.Enabled && !r.Matched {
		MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalPolicyDenied)
		return nil, s.writeOpenAIVideoLocalError(c, 403, "forbidden_error", CodexClientRestrictionMessage(r), nil)
	}

	lease := openaivideo.WorkingLeaseFromContext(ctx)
	if err := lease.SetTransformBytes(3*int64(len(body)) + 64<<10); err != nil {
		return nil, s.writeOpenAIVideoPostUploadFailure(c, err)
	}
	prepared, err := s.prepareAPIKeyVideoBody(ctx, account, model, body)
	if err != nil {
		if blocked, ok := errors.AsType[*OpenAIFastBlockedError](err); ok {
			writeOpenAIFastPolicyBlockedResponse(c, blocked)
			return nil, err
		}
		if IsReasoningEffortPolicyDenied(err) {
			writeOpenAIReasoningEffortPolicyDeniedResponse(c, err)
			return nil, err
		}
		return nil, s.writeOpenAIVideoLocalError(c, 400, "invalid_request_error", "Invalid video request", err)
	}
	path := videoReferencePath(prepared, openaivideo.FileID(ctx))
	if path == "" {
		return nil, s.writeOpenAIVideoLocalError(c, 400, "invalid_request_error", "Invalid staged video reference", nil)
	}

	// Never reuse a remote ID across a URL or credential rotation, even if
	// the database account ID and the local file ID are unchanged.
	destination := sha256.Sum256([]byte(endpoint + "\x00" + key))
	upload := func() (string, func(), error) {
		id, err := s.uploadOpenAIAPIKeyVideo(ctx, account, openaivideo.File(ctx))
		if err != nil {
			return "", nil, err
		}
		return id, s.apiKeyVideoCleanup(account, key, id), nil
	}
	missing := ""
	for {
		remote, cached, err := openaivideo.ForwardFileID(ctx, account.ID, destination, missing, upload)
		if err != nil {
			return nil, s.apiKeyVideoUploadFailure(ctx, c, account, err)
		}
		outbound, err := sjson.SetBytes(prepared, path, remote)
		if err != nil || gjson.GetBytes(outbound, path).String() != remote {
			return nil, s.writeOpenAIVideoLocalError(c, 400, "invalid_request_error", "Invalid staged video reference", err)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		status, headers, payload, err := s.sendAPIKeyVideoRead(ctx, c, account, endpoint, key, outbound)
		if err != nil {
			return nil, s.writeOpenAIVideoPostUploadFailure(c, err)
		}
		if status != http.StatusOK {
			// This specific error is returned by Sub2API before scheduling
			// inference. Neither a generic 404 nor a timeout proves that.
			if status == http.StatusNotFound && gjson.ValidBytes(payload) &&
				gjson.GetBytes(payload, "error.type").String() == "invalid_request_error" &&
				gjson.GetBytes(payload, "error.message").String() == "Video file not found" {
				if cached && missing == "" {
					missing = remote
					continue
				}
				return nil, s.writeOpenAIVideoLocalError(c, http.StatusBadGateway, "upstream_error", openaivideo.ErrFileUnavailable.Error(), openaivideo.ErrFileUnavailable)
			}
			setOpsUpstreamError(c, status, "Upstream video inference failed", "")
			if hit, code, _ := detectOpenAICyberPolicy(payload); hit {
				const msg = "Video rejected by upstream policy"
				MarkOpsCyberPolicy(c, CyberPolicyMark{Code: code, Message: msg, UpstreamStatus: status})
				return nil, s.writeOpenAIVideoLocalError(c, http.StatusForbidden, "content_policy_violation", msg, openaivideo.NewModerationError(http.StatusForbidden, msg))
			}
			if (status == http.StatusBadRequest || status == http.StatusForbidden) && gjson.GetBytes(payload, "error.type").String() == "content_policy_violation" {
				return nil, s.writeOpenAIVideoLocalError(c, status, "content_policy_violation", "Video rejected by upstream moderation", openaivideo.NewModerationError(status, "video rejected by upstream moderation"))
			}
			// Honor normal account cooldowns for future requests without ever
			// returning a retryable failover error for this inference.
			s.handleOpenAIAccountUpstreamError(ctx, account, status, headers, payload, model)
			return nil, s.writeOpenAIVideoPostUploadFailure(c, openaivideo.NewPostUploadStatusError(status))
		}
		return s.finishAPIKeyVideoRead(ctx, c, start, requested, billing, model, headers, outbound, payload)
	}
}

func (s *OpenAIGatewayService) prepareAPIKeyVideoBody(ctx context.Context, account *Account, model string, body []byte) ([]byte, error) {
	if model != gjson.GetBytes(body, "model").String() {
		body = ReplaceModelInBody(body, model)
	}
	body, err := normalizeGPT63ResponsesRequest(body, model)
	if err != nil {
		return nil, err
	}
	body, err = filterOpenAIResponsesNoneReasoningEffortForAccount(account, body)
	if err != nil {
		return nil, err
	}
	if capped, changed, err := enforceOpenAIGPT63PersistentCeilingFromContext(ctx, account, model, body); err != nil {
		return nil, err
	} else if changed {
		body = capped
	}
	return s.applyOpenAIFastPolicyToBody(ctx, account, model, body)
}

// Only edit the validated reference. A prompt may itself mention the local ID.
func videoReferencePath(body []byte, localID string) string {
	if id, matched, err := openaivideo.Reference(body); !matched || err != nil || id != localID {
		return ""
	}
	for i, msg := range gjson.GetBytes(body, "input").Array() {
		for j, part := range msg.Get("content").Array() {
			if part.Get("type").String() == "input_video_reference" && part.Get("file_id").String() == localID {
				return fmt.Sprintf("input.%d.content.%d.file_id", i, j)
			}
		}
	}
	return ""
}

// Retain just the destination needed for cleanup, never the request context,
// caller key, video bytes or a mutable scheduler snapshot.
func (s *OpenAIGatewayService) apiKeyVideoCleanup(a *Account, key, id string) func() {
	target := &Account{
		ID: a.ID, Platform: a.Platform, Type: a.Type, Concurrency: a.Concurrency,
		Credentials: map[string]any{"base_url": a.GetOpenAIBaseURL(), "api_key": key},
		ProxyID:     a.ProxyID, Proxy: a.Proxy,
	}
	return func() {
		if err := s.deleteOpenAIAPIKeyVideo(context.Background(), target, id); err != nil {
			slog.Warn("upstream video cleanup failed; file will expire", "account_id", target.ID, "error", err)
		}
	}
}

func (s *OpenAIGatewayService) apiKeyVideoUploadFailure(ctx context.Context, c *gin.Context, account *Account, err error) error {
	if ctx.Err() != nil || errors.Is(err, openaivideo.ErrBoundElsewhere) {
		return err
	}
	if errors.Is(err, openaivideo.ErrDestinationChanged) {
		MarkOpsClientBusinessLimited(c, OpsClientBusinessLimitedReasonLocalModelConfiguration)
		return s.writeOpenAIVideoLocalError(c, 409, "invalid_request_error", err.Error(), err)
	}
	if errors.Is(err, openaivideo.ErrFileUnavailable) {
		return s.writeOpenAIVideoLocalError(c, http.StatusBadGateway, "upstream_error", err.Error(), err)
	}
	if fileErr, ok := errors.AsType[*openAIAPIKeyVideoFileError](err); ok && fileErr.StatusCode != 0 {
		status := fileErr.StatusCode
		setOpsUpstreamError(c, status, "Upstream video upload rejected", "")
		// Only an explicit rejection of the first upload permits rerouting.
		// A refresh failure, a malformed success, and a lost reply do not.
		if fileErr.rejected && openaivideo.BoundAccountID(ctx) == 0 {
			return newOpenAIUpstreamFailoverError(status, nil, nil, "Upstream video upload rejected", false)
		}
		return s.writeOpenAIVideoPostUploadFailure(c, openaivideo.NewPostUploadStatusError(status))
	}
	return s.writeOpenAIVideoLocalError(c, 502, "upstream_error", "Video upload failed", err)
}

// Use a single authenticated POST. Do not forward downstream Authorization,
// session headers or overrides that could change the file owner's identity.
func (s *OpenAIGatewayService) sendAPIKeyVideoRead(ctx context.Context, c *gin.Context, account *Account, endpoint, key string, body []byte) (int, http.Header, []byte, error) {
	drain := resolveOpenAIVideoDrainTimeout(s.cfg)
	detached, release := detachUpstreamContext(ctx, drain)
	defer release()
	attempt, cancel := httputil.NewUpstreamAttemptContext(detached, drain)
	defer cancel()
	// One non-streaming response may contain all five remote inference turns.
	attempt, stop := context.WithTimeout(attempt, 10*time.Minute)
	defer stop()
	req, err := http.NewRequestWithContext(attempt, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, nil, nil, openaivideo.NewPostUploadStatusError(http.StatusBadGateway)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if ua := account.GetOpenAIUserAgent(); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	start := time.Now()
	resp, err := s.doOpenAIVideoDirectHTTP(req, resolveAccountProxyURL(account), account, false)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(start).Milliseconds())
	if err != nil || resp == nil || resp.Body == nil {
		return 0, nil, nil, openaivideo.NewPostUploadStatusError(http.StatusBadGateway)
	}
	defer func() { _ = resp.Body.Close() }()
	lease := openaivideo.WorkingLeaseFromContext(ctx)
	limit := resolveOpenAIVideoTurnResponseReadLimit(s.cfg)
	if resp.StatusCode != http.StatusOK {
		limit = min(limit, openAIAPIKeyVideoFileResponseLimit)
	}
	payload, err := readOpenAIVideoTurnResponseBody(resp.Body, false, limit, lease)
	if err != nil {
		return 0, nil, nil, err
	}
	return resp.StatusCode, resp.Header, payload, nil
}

func (s *OpenAIGatewayService) finishAPIKeyVideoRead(ctx context.Context, c *gin.Context, start time.Time, requested, billing, model string, headers http.Header, outbound, payload []byte) (*OpenAIForwardResult, error) {
	if !gjson.ValidBytes(payload) || !validAPIKeyVideoResult(payload) {
		return nil, s.writeOpenAIVideoLocalError(c, 502, "upstream_error", "Upstream did not return a video_read result", openaivideo.NewPostUploadStatusError(502))
	}
	usage, ok := extractOpenAIUsageFromJSONBytes(payload)
	if !ok || !openAIUsageHasBillableTokens(usage) {
		return nil, s.writeOpenAIVideoLocalError(c, 502, "upstream_error", "Upstream did not return video usage", openaivideo.NewPostUploadStatusError(502))
	}
	if observer := upstreamResponseModelObserverFromContext(c); observer != nil {
		observer.ObserveOpenAI(payload, "")
	}
	// Sub2API has already aggregated all turns into usage. Record it once.
	result := &OpenAIForwardResult{
		RequestID:                     headers.Get("x-request-id"),
		UpstreamHeaders:               headers,
		ResponseHeaders:               headers,
		ResponseID:                    extractOpenAIResponseIDFromJSONBytes(payload),
		Usage:                         usage,
		Model:                         requested,
		BillingModel:                  billing,
		UpstreamModel:                 model,
		UpstreamResponseModel:         observedUpstreamResponseModel(c),
		UpstreamResponseModelConflict: observedUpstreamResponseModelConflict(c),
		UpstreamResponseServiceTier:   observedUpstreamResponseServiceTier(c),
		ServiceTier:                   resolvedOpenAIUpstreamServiceTier(c, extractOpenAIServiceTierFromBody(outbound)),
		ReasoningEffort:               extractOpenAIReasoningEffortFromBody(outbound, model),
		Duration:                      time.Since(start),
		ClientDisconnect:              ctx.Err() != nil,
	}
	stampOpenAIResponsesUpstreamEndpoint(c, result)
	if result.ClientDisconnect {
		return result, ctx.Err()
	}
	if err := openaivideo.WorkingLeaseFromContext(ctx).SetTurnPayloadBytes(int64(len(payload))); err != nil {
		return result, s.writeOpenAIVideoPostUploadFailure(c, err)
	}
	clientModel := resolveOpenAIVideoClientModel(ctx, requested)
	if from := gjson.GetBytes(payload, "model").String(); from != "" && from != clientModel {
		payload = s.replaceModelInResponseBody(payload, from, clientModel)
	}
	responseheaders.WriteFilteredHeaders(c.Writer.Header(), headers, s.responseHeaderFilter)
	c.Writer.Header().Set("Content-Type", "application/json")
	c.Data(http.StatusOK, "application/json", payload)
	return result, nil
}

func validAPIKeyVideoResult(payload []byte) bool {
	status := gjson.GetBytes(payload, "status").String()
	if (status != "completed" && status != "incomplete") || gjson.GetBytes(payload, "error").IsObject() {
		return false
	}
	var inspected, answer bool
	for _, item := range gjson.GetBytes(payload, "output").Array() {
		switch item.Get("type").String() {
		case "video_read_call":
			inspected = inspected || (item.Get("status").String() == "completed" && item.Get("execution").String() == "server")
		case "message":
			answer = answer || openAIResponsesMessageItemHasVisibleText(item)
		}
	}
	return inspected && (answer || status == "incomplete")
}
