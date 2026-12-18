package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openaivideo"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type videoFilesTestTransport struct {
	HTTPUpstream
	roundTrip func(*http.Request, string, int64, int) (*http.Response, error)
}

func (u videoFilesTestTransport) Do(r *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	if r.Body != nil {
		defer func() { _ = r.Body.Close() }()
	}
	return u.roundTrip(r, proxy, id, concurrency)
}

func newVideoFilesTestAccount(base string) *Account {
	return &Account{
		ID: 77, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 4,
		Credentials: map[string]any{"base_url": base, "api_key": "test-upstream-key"},
		Extra:       map[string]any{OpenAIVideoReadForwardExtraKey: true},
	}
}

func TestOpenAIAPIKeyVideoFilesRoundTrip(t *testing.T) {
	// Exercise the real receiving Store to check multipart framing, purpose,
	// byte-for-byte delivery and the same authorization on cleanup.
	const path = "/gateway/v1/files"
	account := newVideoFilesTestAccount("https://video.example/gateway/v1/responses?region=a")
	proxyID := int64(2)
	account.ProxyID = &proxyID
	account.Proxy = &Proxy{Protocol: "http", Host: "proxy.example", Port: 8080}
	store := openaivideo.NewStore()
	owner, ok := openaivideo.DeriveOwnerHash(1, 1, account.GetOpenAIApiKey())
	require.True(t, ok)
	var calls []string
	transport := videoFilesTestTransport{roundTrip: func(req *http.Request, proxy string, accountID int64, concurrency int) (*http.Response, error) {
		calls = append(calls, req.Method+" "+req.URL.Path)
		require.Equal(t, account.ID, accountID)
		require.Equal(t, account.Concurrency, concurrency)
		require.Equal(t, "http://proxy.example:8080", proxy)
		require.Equal(t, "video.example", req.URL.Host)
		require.Equal(t, "region=a", req.URL.RawQuery)
		require.Equal(t, "Bearer test-upstream-key", req.Header.Get("Authorization"))
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
		require.Equal(t, HTTPUpstreamProfileOpenAI, HTTPUpstreamProfileFromContext(req.Context()))
		deadline, hasDeadline := req.Context().Deadline()
		require.True(t, hasDeadline)

		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = req
		switch req.Method {
		case http.MethodPost:
			require.LessOrEqual(t, time.Until(deadline), openaivideo.DefaultUploadTimeout)
			raw, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Equal(t, int64(len(raw)), req.ContentLength)
			c.Request.Body = io.NopCloser(bytes.NewReader(raw))
			store.Upload(c, owner, ok)
		case http.MethodDelete:
			require.LessOrEqual(t, time.Until(deadline), openAIAPIKeyVideoDeleteTimeout)
			require.Nil(t, req.Body)
			c.Params = gin.Params{{Key: "file_id", Value: strings.TrimPrefix(req.URL.Path, path+"/")}}
			store.Delete(c, owner, ok)
		default:
			t.Fatalf("unexpected method %s", req.Method)
		}
		return w.Result(), nil
	}}
	svc := &OpenAIGatewayService{httpUpstream: transport}
	data := testVideoMP4Bytes()
	id, err := svc.uploadOpenAIAPIKeyVideo(t.Context(), account, data)
	require.NoError(t, err)
	stored, release, found := store.Acquire(owner, ok, id)
	require.True(t, found)
	require.Equal(t, data, stored)
	release()
	require.NoError(t, svc.deleteOpenAIAPIKeyVideo(t.Context(), account, id))
	require.False(t, store.HasFile(owner, ok, id))
	require.NoError(t, svc.deleteOpenAIAPIKeyVideo(t.Context(), account, id), "cleanup after expiry is idempotent")
	require.Equal(t, []string{"POST " + path, "DELETE " + path + "/" + id, "DELETE " + path + "/" + id}, calls)
}

func TestOpenAIAPIKeyVideoFilesValidateBeforeSending(t *testing.T) {
	svc := &OpenAIGatewayService{httpUpstream: videoFilesTestTransport{
		roundTrip: func(*http.Request, string, int64, int) (*http.Response, error) {
			t.Fatal("unexpected request")
			return nil, nil
		},
	}}
	for _, base := range []string{"", "https://api.openai.com/v1", "http://not-allowed.example", "https://user:test-upstream-key@example.org", "invalid"} {
		_, err := svc.uploadOpenAIAPIKeyVideo(t.Context(), newVideoFilesTestAccount(base), testVideoMP4Bytes())
		require.Error(t, err)
		require.NotContains(t, err.Error(), "test-upstream-key")
	}
	account := newVideoFilesTestAccount("https://video.example/api/v1")
	for _, id := range []string{"", "file-", "file-../other", "file-abc%2fdef", "file-abc?key=xyz", "file-" + strings.Repeat("0", 124)} {
		require.Error(t, svc.deleteOpenAIAPIKeyVideo(t.Context(), account, id))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := svc.uploadOpenAIAPIKeyVideo(ctx, account, testVideoMP4Bytes())
	require.ErrorIs(t, err, context.Canceled)
	account.Credentials["api_key"] = ""
	_, err = svc.uploadOpenAIAPIKeyVideo(t.Context(), account, testVideoMP4Bytes())
	require.Error(t, err)
}

func TestOpenAIAPIKeyVideoFilesSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		response   string
		wantStatus int
	}{
		{"rate limit", 429, "test-upstream-key", 429},
		{"redirect", 307, "test-upstream-key", 307},
		{"transport", 0, "test-upstream-key", 0},
		{"invalid ID", 200, `{"id":"file-../test-upstream-key"}`, 0},
		{"oversized", 200, `{"id":"file-valid"}` + strings.Repeat(" ", openAIAPIKeyVideoFileResponseLimit), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := newVideoFilesTestAccount("https://video.example")
			svc := &OpenAIGatewayService{httpUpstream: videoFilesTestTransport{
				roundTrip: func(r *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
					require.Equal(t, "/v1/files", r.URL.Path)
					if tc.status == 0 {
						return nil, errors.New(tc.response)
					}
					return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.response))}, nil
				},
			}}
			id, err := svc.uploadOpenAIAPIKeyVideo(t.Context(), account, testVideoMP4Bytes())
			require.Empty(t, id)
			var fileErr *openAIAPIKeyVideoFileError
			require.ErrorAs(t, err, &fileErr)
			require.Equal(t, tc.wantStatus, fileErr.StatusCode)
			require.NotContains(t, err.Error(), "test-upstream-key")
		})
	}
}
