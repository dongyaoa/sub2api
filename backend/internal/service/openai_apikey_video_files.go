package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openaivideo"
)

const (
	openAIAPIKeyVideoFileResponseLimit = 64 << 10
	openAIAPIKeyVideoDeleteTimeout     = 10 * time.Second
)

// A remote ID is opaque to us but must be a single, unescaped path segment
// before it can be used in the authenticated cleanup request.
var openAIAPIKeyVideoFileID = regexp.MustCompile(`^file-[A-Za-z0-9_-]{1,123}$`)

// Only expose a status or a local diagnostic. An upstream error body, transport
// error or URL can contain credentials, file IDs or the provider's address.
type openAIAPIKeyVideoFileError struct {
	StatusCode int
	rejected   bool
	reason     string
	cause      error // ctx.Err() only
}

func (e *openAIAPIKeyVideoFileError) Error() string {
	if e.StatusCode != 0 {
		return "video file upstream returned HTTP " + strconv.Itoa(e.StatusCode)
	}
	return e.reason
}

func (e *openAIAPIKeyVideoFileError) Unwrap() error { return e.cause }

// Video staging is specific to a configured Sub2API upstream. Never fall back
// to the official Files API, which has different file retention semantics.
func (s *OpenAIGatewayService) openAIAPIKeyVideoResponsesURL(account *Account) (string, error) {
	if s == nil || account == nil || !account.IsOpenAIApiKey() || strings.TrimSpace(account.GetCredential("base_url")) == "" {
		return "", &openAIAPIKeyVideoFileError{reason: "video forwarding requires a custom OpenAI API key endpoint"}
	}
	base, err := s.validateUpstreamBaseURL(account.GetOpenAIBaseURL())
	if err != nil || isOfficialOpenAIModelsBaseURL(base) {
		return "", &openAIAPIKeyVideoFileError{reason: "invalid video upstream base URL"}
	}
	endpoint, err := url.Parse(buildOpenAIResponsesURLForPlatform(account.Platform, base))
	if err != nil || endpoint.User != nil || !strings.HasSuffix(endpoint.Path, "/responses") {
		return "", &openAIAPIKeyVideoFileError{reason: "invalid video upstream endpoint"}
	}
	return endpoint.String(), nil
}

func (s *OpenAIGatewayService) uploadOpenAIAPIKeyVideo(ctx context.Context, account *Account, data []byte) (string, error) {
	if len(data) == 0 || int64(len(data)) > openaivideo.DefaultMaxFileBytes {
		return "", &openAIAPIKeyVideoFileError{reason: "invalid staged video size"}
	}
	ctx, cancel := context.WithTimeout(ctx, openaivideo.DefaultUploadTimeout)
	defer cancel()
	body, err := s.doOpenAIAPIKeyVideoFileRequest(ctx, account, http.MethodPost, "", data)
	if err != nil {
		return "", err
	}
	var file struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &file) != nil || !openAIAPIKeyVideoFileID.MatchString(file.ID) {
		return "", &openAIAPIKeyVideoFileError{reason: "invalid upstream video file ID"}
	}
	return file.ID, nil
}

func (s *OpenAIGatewayService) deleteOpenAIAPIKeyVideo(ctx context.Context, account *Account, fileID string) error {
	if !openAIAPIKeyVideoFileID.MatchString(fileID) {
		return &openAIAPIKeyVideoFileError{reason: "invalid upstream video file ID"}
	}
	ctx, cancel := context.WithTimeout(ctx, openAIAPIKeyVideoDeleteTimeout)
	defer cancel()
	_, err := s.doOpenAIAPIKeyVideoFileRequest(ctx, account, http.MethodDelete, fileID, nil)
	return err
}

func (s *OpenAIGatewayService) doOpenAIAPIKeyVideoFileRequest(ctx context.Context, account *Account, method, fileID string, data []byte) ([]byte, error) {
	responsesURL, err := s.openAIAPIKeyVideoResponsesURL(account)
	if err != nil {
		return nil, err
	}
	key := strings.TrimSpace(account.GetOpenAIApiKey())
	if s.httpUpstream == nil || key == "" || strings.ContainsAny(key, "\r\n") {
		return nil, &openAIAPIKeyVideoFileError{reason: "video file upstream is not configured"}
	}
	if err := ctx.Err(); err != nil {
		return nil, &openAIAPIKeyVideoFileError{reason: "video file request canceled", cause: err}
	}
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
	req, err := http.NewRequestWithContext(ctx, method, responsesURL, nil)
	if err != nil {
		return nil, &openAIAPIKeyVideoFileError{reason: "invalid video file request"}
	}
	// Derive the sibling path even when the configured base already includes
	// /v1/responses. Preserve any upstream path prefix and query parameters.
	req.URL.Path = strings.TrimSuffix(req.URL.Path, "/responses") + "/files"
	if method == http.MethodDelete {
		req.URL.Path += "/" + fileID
	} else if err := setOpenAIAPIKeyVideoMultipart(req, data); err != nil {
		return nil, &openAIAPIKeyVideoFileError{reason: "failed to encode video file upload"}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")

	resp, err := s.httpUpstream.Do(req, resolveAccountProxyURL(account), account.ID, account.Concurrency)
	if err != nil || resp == nil {
		return nil, &openAIAPIKeyVideoFileError{reason: "video file upstream request failed", cause: ctx.Err()}
	}
	if resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if method == http.MethodDelete && resp.StatusCode == http.StatusNotFound {
		return nil, nil // already expired or deleted
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		failure := &openAIAPIKeyVideoFileError{StatusCode: resp.StatusCode}
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusTooManyRequests:
			failure.rejected = true
		case http.StatusServiceUnavailable:
			// A generic proxy 5xx can mask a completed upload. Only fail over
			// when Sub2API explicitly rejected staging before committing the file.
			if resp.Body != nil {
				var envelope struct {
					Error struct{ Code string }
				}
				raw, readErr := io.ReadAll(io.LimitReader(resp.Body, openAIAPIKeyVideoFileResponseLimit+1))
				failure.rejected = readErr == nil && len(raw) <= openAIAPIKeyVideoFileResponseLimit &&
					json.Unmarshal(raw, &envelope) == nil && envelope.Error.Code == "video_storage_full"
			}
		}
		return nil, failure
	}
	if resp.Body == nil {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, openAIAPIKeyVideoFileResponseLimit+1))
	if err != nil || len(body) > openAIAPIKeyVideoFileResponseLimit {
		return nil, &openAIAPIKeyVideoFileError{reason: "invalid video file upstream response", cause: ctx.Err()}
	}
	return body, nil
}

// Buffer only the multipart envelope. Streaming the leased MP4 between the two
// pieces avoids another copy of up to 32 MiB and keeps Content-Length exact.
func setOpenAIAPIKeyVideoMultipart(req *http.Request, data []byte) error {
	var envelope bytes.Buffer
	writer := multipart.NewWriter(&envelope)
	if err := writer.WriteField("purpose", "user_data"); err != nil {
		return err
	}
	if _, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="file"; filename="video.mp4"`},
		"Content-Type":        {"video/mp4"},
	}); err != nil {
		return err
	}
	split := envelope.Len()
	if err := writer.Close(); err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.ContentLength = int64(envelope.Len() + len(data))
	req.Body = io.NopCloser(io.MultiReader(
		bytes.NewReader(envelope.Bytes()[:split]),
		bytes.NewReader(data),
		bytes.NewReader(envelope.Bytes()[split:]),
	))
	return nil
}
