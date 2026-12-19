package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
)

const OpenAIEndpointCapabilitySeedanceQueue OpenAIEndpointCapability = "seedance_queue"

func IsSeedanceQueueModel(model string) bool {
	return model == "seedance-2.5" || model == "seedance-2.5-pro"
}

type SeedanceQueueStatus struct {
	State            string
	Error            string
	Model            string
	Progress         int
	ErrorCode        string
	CreatedAt        int64
	CompletedAt      int64
	OutputSeconds    float64
	ReferenceSeconds float64
	VideoURL         string
}

// SeedanceQueueHTTPError carries a client-safe description of an upstream failure.
type SeedanceQueueHTTPError struct {
	StatusCode          int
	Message             string
	upstreamStatus      int
	permanent           bool
	diagnosticReason    string
	submissionErrorCode string
	submissionTraceID   string
}

func (e *SeedanceQueueHTTPError) Error() string { return e.Message }

// IsPermanentSeedanceQueueError distinguishes definitive client-side rejections
// from temporary upstream outages and throttling responses.
func IsPermanentSeedanceQueueError(err error) bool {
	var queueErr *SeedanceQueueHTTPError
	if !errors.As(err, &queueErr) {
		return false
	}
	if queueErr.permanent {
		return true
	}
	code := queueErr.upstreamStatus
	if code == 0 {
		code = queueErr.StatusCode
	}
	return isDefinitiveVideoHTTPRejection(code)
}

func (s *OpenAIGatewayService) seedanceQueueRequest(ctx context.Context, account *Account, operation, model, id string, payload []byte, idem string) (*http.Response, error) {
	configurationError := func(message string) error {
		return &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: message, permanent: operation == "submit"}
	}
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || !IsSeedanceQueueModel(model) {
		return nil, configurationError("invalid Seedance queue account or model")
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, configurationError("invalid Seedance queue base URL")
	}
	u, err := url.Parse(base)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, configurationError("invalid Seedance queue base URL")
	}
	target := strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1") + "/queue/" + operation + "/" + model
	method := http.MethodPost
	if operation != "submit" {
		if id == "" || validateUpstreamPathSegment("Seedance task ID", id) != nil {
			return nil, errors.New("invalid Seedance task ID")
		}
		target += "/" + url.PathEscape(id)
		method = http.MethodGet
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, configurationError("Seedance queue account has no API key")
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, target, bytes.NewReader(payload))
	if err != nil {
		return nil, configurationError("invalid Seedance queue request")
	}
	req.Header.Set("Authorization", "Key "+token)
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	if operation == "content" {
		req.Header.Set("Accept", "video/mp4")
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	if method == http.MethodPost && idem != "" {
		// Every retry must use the task's stored key, even when the account
		// supplies custom headers for its upstream.
		for name := range req.Header {
			if strings.EqualFold(name, "Idempotency-Key") {
				delete(req.Header, name)
			}
		}
		req.Header.Set("Idempotency-Key", idem)
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Seedance queue connection failed"}
	}
	if operation == "content" && seedanceQueueContentRedirect(resp.StatusCode) {
		resp, err = s.followSeedanceQueueContent(ctx, req.URL, resp, account, proxy)
		if err != nil {
			return nil, err
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer func() { _ = resp.Body.Close() }()
		code := resp.StatusCode
		switch {
		case code == http.StatusUnauthorized || code == http.StatusForbidden || code < 400:
			code = http.StatusBadGateway
		}
		message := fmt.Sprintf("Seedance queue returned HTTP %d", resp.StatusCode)
		var data []byte
		if operation == "submit" || resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			data, _ = readUpstreamResponseBodyLimited(resp.Body, 64<<10)
		}
		if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnprocessableEntity {
			message = seedanceQueueErrorMessage(data, token, message)
		}
		upstreamStatus := resp.StatusCode
		if operation != "submit" && (upstreamStatus == http.StatusUnauthorized || upstreamStatus == http.StatusForbidden) {
			upstreamStatus = 0 // Credential correction can recover an existing job.
		}
		failure := &SeedanceQueueHTTPError{StatusCode: code, Message: message, upstreamStatus: upstreamStatus}
		if operation == "submit" && isDefinitiveVideoHTTPRejection(upstreamStatus) {
			evidence := videoCreationEvidence(resp.Header, data, token)
			failure.submissionErrorCode, failure.submissionTraceID = evidence.code, evidence.trace
		}
		return nil, failure
	}
	return resp, nil
}

func seedanceQueueContentRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

// Follow signed media redirects one hop at a time. An unauthenticated new
// request also avoids copying account header overrides with arbitrary names.
// The transport resolves every hop under the shared public-hosts-only policy.
func (s *OpenAIGatewayService) followSeedanceQueueContent(ctx context.Context, previous *url.URL, resp *http.Response, account *Account, proxy string, byteRange ...string) (*http.Response, error) {
	const maxRedirects = 5
	for hop := 0; seedanceQueueContentRedirect(resp.StatusCode); hop++ {
		location := strings.TrimSpace(resp.Header.Get("Location"))
		_ = resp.Body.Close()
		if hop >= maxRedirects {
			return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Too many Seedance video download redirects"}
		}
		next, err := previous.Parse(location)
		if location == "" || err != nil {
			return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid video download redirect"}
		}
		resp, err = s.publicVideoGET(ctx, next, account, proxy, byteRange...)
		if err != nil {
			return nil, err
		}
		previous = next
	}
	return resp, nil
}

// Signed media links are public. Never copy the API token, cookies or account
// header overrides, even for the first GET or a redirect to the API origin.
func validPublicVideoURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" &&
		!urlvalidator.IsBlockedHost(strings.TrimSuffix(u.Hostname(), "."))
}

func (s *OpenAIGatewayService) publicVideoGET(ctx context.Context, next *url.URL, account *Account, proxy string, byteRange ...string) (*http.Response, error) {
	if !validPublicVideoURL(next) {
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid video download or redirect URL"}
	}
	requestCtx := WithHTTPUpstreamPublicHostsOnly(WithHTTPUpstreamRedirectsDisabled(ctx))
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, next.String(), nil)
	if err != nil {
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid video download request"}
	}
	req.Header.Set("Accept", "video/mp4, application/octet-stream")
	if len(byteRange) > 0 && byteRange[0] != "" {
		req.Header.Set("Range", byteRange[0])
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Video download failed"}
	}
	return resp, nil
}

func (s *OpenAIGatewayService) seedanceQueueJSON(ctx context.Context, account *Account, operation, model, id string, payload []byte, idem string) ([]byte, error) {
	resp, err := s.seedanceQueueRequest(ctx, account, operation, model, id, payload, idem)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := readUpstreamResponseBodyLimited(resp.Body, 1<<20)
	if err != nil || !json.Valid(data) || !gjson.ParseBytes(data).IsObject() {
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid Seedance queue response"}
	}
	return data, nil
}

func (s *OpenAIGatewayService) CreateSeedanceQueue(ctx context.Context, account *Account, model string, payload []byte, idem string) (string, error) {
	data, err := s.seedanceQueueJSON(ctx, account, "submit", model, "", payload, idem)
	if err != nil {
		return "", err
	}
	requestID := gjson.GetBytes(data, "request_id")
	id := strings.TrimSpace(requestID.String())
	if requestID.Type != gjson.String || id == "" || validateUpstreamPathSegment("Seedance task ID", id) != nil {
		return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Seedance queue returned an invalid task ID"}
	}
	return id, nil
}

func (s *OpenAIGatewayService) GetSeedanceQueueStatus(ctx context.Context, account *Account, model, id string) (SeedanceQueueStatus, error) {
	data, err := s.seedanceQueueJSON(ctx, account, "status", model, id, nil, "")
	if err != nil {
		return SeedanceQueueStatus{}, err
	}
	if returnedID := gjson.GetBytes(data, "request_id"); returnedID.Exists() && returnedID.String() != id {
		return SeedanceQueueStatus{}, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Seedance queue returned the wrong task ID"}
	}
	switch strings.ToUpper(strings.TrimSpace(gjson.GetBytes(data, "status").String())) {
	case "IN_QUEUE", "QUEUED", "PENDING":
		return SeedanceQueueStatus{State: "queued"}, nil
	case "IN_PROGRESS", "RUNNING", "PROCESSING":
		return SeedanceQueueStatus{State: "in_progress"}, nil
	case "COMPLETED", "SUCCEEDED":
		if terminal, found := seedanceQueueResult(data, account); found {
			return terminal, nil
		}
		// COMPLETED can describe a finished run without a deliverable video.
		// Confirm the result before the task worker records a billable success.
		result, resultErr := s.seedanceQueueJSON(ctx, account, "response", model, id, nil, "")
		if resultErr != nil {
			var httpErr *SeedanceQueueHTTPError
			if errors.As(resultErr, &httpErr) && httpErr.StatusCode == http.StatusUnprocessableEntity {
				return SeedanceQueueStatus{State: "failed", Error: httpErr.Message}, nil
			}
			return SeedanceQueueStatus{}, resultErr
		}
		if terminal, found := seedanceQueueResult(result, account); found {
			return terminal, nil
		}
		return SeedanceQueueStatus{State: "failed", Error: "Seedance generation finished without a video"}, nil
	case "FAILED", "CANCELLED", "CANCELED", "EXPIRED":
		msg := seedanceQueueErrorMessage(data, strings.TrimSpace(account.GetCredential("api_key")), "Seedance video generation failed")
		return SeedanceQueueStatus{State: "failed", Error: msg}, nil
	default:
		return SeedanceQueueStatus{}, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Unknown Seedance queue task status"}
	}
}

func seedanceQueueResult(data []byte, account *Account) (SeedanceQueueStatus, bool) {
	for _, prefix := range []string{"", "result.", "response."} {
		v := gjson.GetBytes(data, prefix+"error")
		if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" || v.IsObject() && len(v.Map()) > 0 || v.Type == gjson.True {
			object := data
			if prefix != "" {
				object = []byte(gjson.GetBytes(data, strings.TrimSuffix(prefix, ".")).Raw)
			}
			message := seedanceQueueErrorMessage(object, account.GetCredential("api_key"), "Seedance video generation failed")
			return SeedanceQueueStatus{State: "failed", Error: message}, true
		}
	}
	for _, field := range []string{"video.url", "result.video.url", "response.video.url"} {
		value := gjson.GetBytes(data, field)
		if value.Type != gjson.String {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(value.String()))
		if err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" {
			return SeedanceQueueStatus{State: "completed"}, true
		}
	}
	return SeedanceQueueStatus{}, false
}

func seedanceQueueErrorMessage(data []byte, token, fallback string) string {
	for _, key := range []string{"error.message", "error", "detail.0.msg", "detail", "message"} {
		v := gjson.GetBytes(data, key)
		if v.Type == gjson.String && strings.TrimSpace(v.String()) != "" {
			msg := strings.TrimSpace(v.String())
			if token != "" {
				msg = strings.ReplaceAll(msg, token, "[redacted]")
			}
			return truncateUTF8(redactContentModerationSecrets(sanitizeUpstreamErrorMessage(msg)), 1024)
		}
	}
	return fallback
}

// OpenSeedanceQueueContent streams the upstream video. The caller owns the response body.
func (s *OpenAIGatewayService) OpenSeedanceQueueContent(ctx context.Context, account *Account, model, id string) (*http.Response, error) {
	resp, err := s.seedanceQueueRequest(ctx, account, "content", model, id, nil, "")
	if err != nil {
		return nil, err
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
	if mediaType != "video/mp4" && mediaType != "application/octet-stream" {
		_ = resp.Body.Close()
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Seedance queue did not return a video"}
	}
	return resp, nil
}
