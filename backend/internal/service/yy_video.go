package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// videoCreateDiagnostic returns bounded, operator-only evidence. Neither provider
// text, URLs, headers, credentials nor the generation prompt enter these fields.
func videoCreateDiagnostic(err error) (string, int) {
	var e *SeedanceQueueHTTPError
	if errors.As(err, &e) {
		if e.diagnosticReason != "" {
			return e.diagnosticReason, e.upstreamStatus
		}
		if e.upstreamStatus > 0 {
			return "upstream_http_error", e.upstreamStatus
		}
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "transport_canceled", 0
	case errors.Is(err, context.DeadlineExceeded):
		return "transport_timeout", 0
	default:
		return "transport_failure", 0
	}
}

// A typed DNS/dial/certificate error before any connection was acquired
// cannot have submitted the POST. EOF, read timeouts, resets and failures
// on previously acquired connections have no such guarantee.
func videoTransportFailure(err error, connected bool) (reason string, notSent bool) {
	var preflight *HTTPUpstreamPreflightError
	if errors.As(err, &preflight) {
		switch preflight.Stage {
		case "host_validation":
			var dns *net.DNSError
			if errors.As(err, &dns) {
				return "transport_dns", true
			}
			return "preflight_host_validation", true
		case "client_setup":
			return "preflight_client_setup", true
		}
	}
	var dns *net.DNSError
	var op *net.OpError
	var certificate *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var netErr net.Error
	switch {
	case errors.As(err, &dns):
		return "transport_dns", !connected
	case errors.As(err, &op) && op.Op == "dial":
		return "transport_dial", !connected
	case errors.As(err, &certificate) || errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid):
		return "transport_tls", !connected
	case errors.Is(err, context.Canceled):
		return "transport_canceled", false
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return "transport_timeout", false
	default:
		return "transport_failure", false
	}
}

func (s *OpenAIGatewayService) videoAPIRequest(ctx context.Context, account *Account, model, id string, payload []byte, content bool, byteRange string) (*http.Response, error) {
	create := id == "" && !content
	configError := func(message string) error {
		return &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: message, permanent: create, diagnosticReason: "configuration_invalid"}
	}
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey || (!IsYYVideoModel(model) && !IsYYCommonVideoModel(model) && ProviderVideoEndpoint(model) == "") {
		return nil, configError("invalid video account or model")
	}
	if create && IsYYCommonVideoModel(model) && !account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityYY2CommonVideo) {
		return nil, configError("YY common video requires a common-video account")
	}
	token := strings.TrimSpace(account.GetCredential("api_key"))
	if token == "" {
		return nil, configError("video account has no API key")
	}
	base, err := s.validateUpstreamBaseURL(account.GetCredential("base_url"))
	if err != nil {
		return nil, configError("invalid video base URL")
	}
	u, err := url.Parse(base)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, configError("invalid video base URL")
	}
	target := videoAPIBase(base) + "/videos"
	method := http.MethodPost
	if !create {
		if id == "" || id != strings.TrimSpace(id) || validateUpstreamPathSegment("video ID", id) != nil {
			return nil, errors.New("invalid video task ID")
		}
		target += "/" + url.PathEscape(id)
		if content {
			target += "/content"
		}
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), method, target, bytes.NewReader(payload))
	if err != nil {
		return nil, configError("invalid video request")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if create {
		req.Header.Set("Content-Type", "application/json")
	}
	if content {
		req.Header.Set("Accept", "video/*, application/octet-stream")
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	var gotConn atomic.Bool
	if create {
		// Some providers lack idempotency. A header override must not
		// accidentally enable automatic POST replay in Go's transport.
		for name := range req.Header {
			if strings.EqualFold(name, "Idempotency-Key") || strings.EqualFold(name, "X-Idempotency-Key") {
				delete(req.Header, name)
			}
		}
		req.GetBody = nil
		trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { gotConn.Store(true) }}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	}
	if content && byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		if create {
			reason, notSent := videoTransportFailure(err, gotConn.Load())
			failure := &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video connection failed", diagnosticReason: reason, permanent: notSent}
			// Preserve cancellation checks without exposing URLs in transport errors.
			if ctx.Err() != nil {
				return nil, errors.Join(failure, ctx.Err())
			}
			return nil, failure
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video connection failed"}
	}
	if content && seedanceQueueContentRedirect(resp.StatusCode) {
		resp, err = s.followSeedanceQueueContent(ctx, req.URL, resp, account, proxy, byteRange)
		if err != nil {
			return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video download redirect failed"}
		}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	code, actual := resp.StatusCode, resp.StatusCode
	msg := fmt.Sprintf("video returned HTTP %d", code)
	var data []byte
	if create || code == http.StatusBadRequest || code == http.StatusUnprocessableEntity {
		data, _ = readUpstreamResponseBodyLimited(resp.Body, 64<<10)
	}
	if code < 400 || code == http.StatusUnauthorized || code == http.StatusForbidden {
		code = http.StatusBadGateway
		if !create {
			actual = 0
		}
	} else if code == http.StatusBadRequest || code == http.StatusUnprocessableEntity {
		msg = seedanceQueueErrorMessage(data, token, msg)
	}
	failure := &SeedanceQueueHTTPError{StatusCode: code, Message: msg, upstreamStatus: actual, diagnosticReason: "upstream_http_error"}
	if create && isDefinitiveVideoHTTPRejection(actual) {
		evidence := videoCreationEvidence(resp.Header, data, token)
		failure.submissionErrorCode, failure.submissionTraceID = evidence.code, evidence.trace
	}
	return nil, failure
}

func readVideoAPIObject(resp *http.Response) ([]byte, error) {
	defer func() { _ = resp.Body.Close() }()
	data, err := readUpstreamResponseBodyLimited(resp.Body, 1<<20)
	reason := ""
	switch {
	case errors.Is(err, ErrUpstreamResponseBodyTooLarge):
		reason = "response_too_large"
	case err != nil:
		reason = "response_read_failed"
	case !gjson.ValidBytes(data):
		reason = "response_invalid_json"
	case !gjson.ParseBytes(data).IsObject():
		reason = "response_not_object"
	}
	if reason != "" {
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid video response", diagnosticReason: reason, upstreamStatus: resp.StatusCode}
	}
	return data, nil
}

// YY's documented API does not guarantee upstream request idempotency. The
// task worker persists its attempt before this POST and never replays it.
func (s *OpenAIGatewayService) CreateYYVideo(ctx context.Context, account *Account, model string, payload []byte, _ string) (string, error) {
	if !IsYYVideoModel(model) && !IsYYCommonVideoModel(model) {
		return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Invalid video model", permanent: true, diagnosticReason: "configuration_invalid"}
	}
	if gjson.GetBytes(payload, "model").String() != model {
		var err error
		payload, err = sjson.SetBytes(payload, "model", model)
		if err != nil {
			return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadRequest, Message: "Invalid video model mapping", permanent: true, diagnosticReason: "configuration_invalid"}
		}
	}
	return s.postVideoTask(ctx, account, model, payload)
}

func (s *OpenAIGatewayService) postVideoTask(ctx context.Context, account *Account, model string, payload []byte) (string, error) {
	resp, err := s.videoAPIRequest(ctx, account, model, "", payload, false, "")
	if err != nil {
		return "", err
	}
	data, err := readVideoAPIObject(resp)
	if err != nil {
		return "", err
	}
	raw := gjson.GetBytes(data, "id")
	id := strings.TrimSpace(raw.String())
	reason := ""
	switch {
	case !raw.Exists():
		reason = "task_id_missing"
	case raw.Type != gjson.String:
		reason = "task_id_not_string"
	case id == "" || validateUpstreamPathSegment("video ID", id) != nil:
		reason = "task_id_invalid"
	}
	if reason != "" {
		return "", &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video returned an invalid task ID", diagnosticReason: reason, upstreamStatus: resp.StatusCode}
	}
	return id, nil
}

func (s *OpenAIGatewayService) GetYYVideoStatus(ctx context.Context, account *Account, model, id string) (SeedanceQueueStatus, error) {
	if id == "" {
		return SeedanceQueueStatus{}, errors.New("missing video task ID")
	}
	return s.readVideoTask(ctx, account, model, id, "")
}

func (s *OpenAIGatewayService) readVideoTask(ctx context.Context, account *Account, model, id, provider string) (SeedanceQueueStatus, error) {
	resp, err := s.videoAPIRequest(ctx, account, model, id, nil, false, "")
	if err != nil {
		return SeedanceQueueStatus{}, err
	}
	data, err := readVideoAPIObject(resp)
	if err != nil {
		return SeedanceQueueStatus{}, err
	}
	if returned := gjson.GetBytes(data, "id"); returned.Type != gjson.String || returned.String() != id {
		return SeedanceQueueStatus{}, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video returned a mismatched task ID"}
	}
	st := SeedanceQueueStatus{
		State:       gjson.GetBytes(data, "status").String(),
		Progress:    min(100, max(0, int(gjson.GetBytes(data, "progress").Int()))),
		CreatedAt:   gjson.GetBytes(data, "created_at").Int(),
		CompletedAt: gjson.GetBytes(data, "completed_at").Int(),
	}
	if returnedModel := gjson.GetBytes(data, "model"); returnedModel.Type == gjson.String {
		st.Model = returnedModel.String()
	}
	if isCurrentVideoProvider(provider) {
		if st.Model != "" && st.Model != model {
			return SeedanceQueueStatus{}, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Mismatched video task model"}
		}
		normalizeProviderStatus(&st, data, provider)
	}
	switch st.State {
	case "queued", "in_progress", "completed":
	case "failed":
		st.Error = seedanceQueueErrorMessage(data, account.GetCredential("api_key"), "video generation failed")
		errorCode := gjson.GetBytes(data, "error.code").String()
		if validateUpstreamPathSegment("YY error code", errorCode) == nil && !strings.Contains(errorCode, account.GetCredential("api_key")) {
			st.ErrorCode = errorCode
		}
	default:
		return SeedanceQueueStatus{}, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "Unknown video task status"}
	}
	if st.State == "completed" && provider == "" {
		// seconds and duration_seconds describe the requested generation and
		// may be echoed unchanged. Only output-specific metadata proves runtime.
		st.OutputSeconds = videoSeconds(gjson.ParseBytes(data), "output_seconds", "video.duration")
	}
	return st, nil
}

// OpenYYVideoContent leaves the media response body open for the caller.
func (s *OpenAIGatewayService) OpenYYVideoContent(ctx context.Context, account *Account, model, id string) (*http.Response, error) {
	return s.OpenYYVideoContentRange(ctx, account, model, id, "")
}

func (s *OpenAIGatewayService) OpenYYVideoContentRange(ctx context.Context, account *Account, model, id, byteRange string) (*http.Response, error) {
	resp, err := s.videoAPIRequest(ctx, account, model, id, nil, true, byteRange)
	if err != nil {
		return nil, err
	}
	return checkedVideoContent(resp)
}

func checkedVideoContent(resp *http.Response) (*http.Response, error) {
	mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
	if (resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent) || (!strings.HasPrefix(mediaType, "video/") && mediaType != "application/octet-stream") {
		_ = resp.Body.Close()
		return nil, &SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: "video did not return video content"}
	}
	return resp, nil
}
