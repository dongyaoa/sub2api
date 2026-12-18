package handler

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekToolForwardAndCharge(t *testing.T) {
	tests := []struct {
		tool, request, responseType, response string
		expectedCharge                        float64
	}{
		{"search", `{"query":"今天的新闻","count":1}`, "application/json", `{"results":[{"title":"news"}]}`, 0.005},
		{"fetch", `{"url":"https://example.org"}`, "application/json", `{"title":"title","content":"content"}`, 0.005},
		{"ocr", "", "application/json", "\n" + `{"page_count":3,"pages":[{"index":0},{"index":1},{"index":2}]}`, 3 * 0.0015},
		{"tts", `{"text":"你好 A"}`, "audio/wav", string(audioSpeechHandlerWAV), 6 * 300.0 / 1e6},
		{"asr", "", "application/json", `{"duration_ms":3200,"text":"words"}`, 0.00086667}, // 4 seconds at $0.78/hour, settled to 8 decimal places.
	}
	for _, platform := range []string{service.PlatformDeepseek, service.PlatformOpenAI} {
		t.Run(platform, func(t *testing.T) {
			f := newAudioSpeechHandlerFixture(t, platform)
			f.key.Group.RateMultiplier = 1
			delete(f.accounts.accounts[0].Credentials, "model_mapping")
			for _, tc := range tests {
				t.Run(tc.tool, func(t *testing.T) {
					path := "/v1/tools/" + tc.tool
					f.upstream.respond = func(req *http.Request, _ int) (*http.Response, error) {
						require.Equal(t, path, req.URL.Path)
						return audioSpeechHandlerResponse(http.StatusOK, tc.responseType, []byte(tc.response)), nil
					}
					commandsBefore := len(f.billing.commands)
					body, contentType := []byte(tc.request), "application/json"
					if tc.tool == "ocr" || tc.tool == "asr" {
						body, contentType = deepSeekTestUpload(t, tc.tool)
					}
					rec := deepSeekToolRequest(f, tc.tool, contentType, body)
					require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
					require.Equal(t, tc.response, rec.Body.String())
					require.Equal(t, body, f.upstream.bodies[len(f.upstream.bodies)-1])
					require.Len(t, f.billing.commands, commandsBefore+1, "each accepted operation must settle, even with a reused supplier ID")
					require.InDelta(t, tc.expectedCharge, f.billing.commands[commandsBefore].BalanceCost, 1e-12)
					require.Len(t, f.usage.created, 1)
					log := <-f.usage.created
					require.Equal(t, "deepseek-tools-"+tc.tool, log.RequestedModel)
					require.Equal(t, path, *log.InboundEndpoint)
					require.Equal(t, path, *log.UpstreamEndpoint)
					f.assertReleased(t, 0)
				})
			}
		})
	}
}

func TestDeepSeekToolAliasFailoverChargesOnlySuccessfulAccount(t *testing.T) {
	const (
		canonical = "deepseek-tools-search"
		short     = "deepseek-search"
		path      = "/v1/tools/search"
	)
	body := []byte(`{"query":"今天的新闻","model":"provider-option","count":1}`)
	for _, platform := range []string{service.PlatformDeepseek, service.PlatformComposite} {
		t.Run(platform, func(t *testing.T) {
			f := newAudioSpeechHandlerFixture(t, service.PlatformDeepseek)
			f.key.Group.Platform = platform
			f.key.Group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{short}}
			first := &f.accounts.accounts[0]
			first.Credentials["model_mapping"] = map[string]any{canonical: canonical}
			second := *first
			second.ID, second.Priority = 4305, 1
			second.AccountGroups = []service.AccountGroup{{AccountID: second.ID, GroupID: *f.key.GroupID}}
			second.Credentials = map[string]any{
				"api_key": "second-test-key", "base_url": "https://second.example/v1",
				"model_mapping": map[string]any{short: short},
			}

			req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if platform == service.PlatformComposite {
				first.Platform = service.PlatformOpenAI
				req = req.WithContext(service.WithCompositeRouteDecision(req.Context(), service.CompositeRouteDecision{
					Matched: true, GroupID: *f.key.GroupID, PublicModel: canonical,
					Source: service.CompositeRouteSourceAccountPool, RequiredClaimStrength: service.CompositeClaimExplicit,
					CandidatePlatforms: []string{service.PlatformDeepseek, service.PlatformOpenAI},
				}))
			}
			f.accounts.accounts = append(f.accounts.accounts, second)
			f.upstream.respond = func(r *http.Request, attempt int) (*http.Response, error) {
				require.Equal(t, path, r.URL.Path)
				require.Equal(t, 1, f.cache.count(), "one active balance reservation per operation")
				if attempt == 1 {
					return audioSpeechHandlerResponse(http.StatusNotFound, "application/json", []byte(`{"error":"not supported"}`)), nil
				}
				require.Equal(t, "second.example", r.URL.Host)
				return audioSpeechHandlerResponse(http.StatusOK, "application/json", []byte(`{"results":[{"title":"news"}]}`)), nil
			}

			rec := httptest.NewRecorder()
			deepSeekTestRouter(f, "search").ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, []int64{first.ID, second.ID}, f.upstream.accountIDs)
			require.Equal(t, [][]byte{body, body}, f.upstream.bodies)
			require.Len(t, f.billing.commands, 1)
			charge := f.billing.commands[0]
			require.Equal(t, second.ID, charge.AccountID)
			require.Equal(t, canonical, charge.Model)
			require.InDelta(t, 0.005*f.key.Group.RateMultiplier, charge.BalanceCost, 1e-12)
			require.Len(t, f.usage.created, 1)
			log := <-f.usage.created
			require.Equal(t, canonical, log.RequestedModel)
			require.NotNil(t, log.UpstreamModel)
			require.Equal(t, short, *log.UpstreamModel)
			f.assertReleased(t, 0)
		})
	}
}

func TestDeepSeekToolShortAllowlistDoesNotPermitOtherTools(t *testing.T) {
	f := newAudioSpeechHandlerFixture(t, service.PlatformDeepseek)
	f.key.Group.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"deepseek-search"}}
	delete(f.accounts.accounts[0].Credentials, "model_mapping")
	rec := deepSeekToolRequest(f, "fetch", "application/json", []byte(`{"url":"https://example.org","model":"deepseek-search"}`))
	require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), "deepseek-tools-fetch")
	require.Empty(t, f.upstream.requests)
	require.Empty(t, f.billing.commands)
	f.assertReleased(t, 0)
}

func TestDeepSeekToolFailuresDoNotCharge(t *testing.T) {
	f := newAudioSpeechHandlerFixture(t, service.PlatformDeepseek)
	delete(f.accounts.accounts[0].Credentials, "model_mapping")
	f.upstream.respond = func(*http.Request, int) (*http.Response, error) {
		return audioSpeechHandlerResponse(http.StatusBadRequest, "application/json", []byte(`{"error":"missing query"}`)), nil
	}
	rec := deepSeekToolRequest(f, "search", "application/json", []byte(`{"query":"invalid provider query"}`))
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.Len(t, f.upstream.requests, 1)
	require.Empty(t, f.billing.commands)
	require.Empty(t, f.usage.created)
	f.assertReleased(t, 0)

	f.key.Group.Platform = service.PlatformGrok
	rec = deepSeekToolRequest(f, "search", "application/json", []byte(`{"query":"hi"}`))
	require.Equal(t, http.StatusNotFound, rec.Code)
	require.Len(t, f.upstream.requests, 1)
}

func TestDeepSeekToolEmptyResultsRemainUsableAndFree(t *testing.T) {
	for _, tc := range []struct {
		tool, request, response string
	}{
		{"search", `{"query":"unmatched"}`, `{"results":[]}`},
		{"fetch", `{"url":"https://example.org"}`, `{"content":""}`},
		{"ocr", "", "\n" + `{"page_count":0,"pages":[]}`},
		{"ocr", "", "\n" + `{"error":{"message":"Recognition timed out"}}`},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			f := newAudioSpeechHandlerFixture(t, service.PlatformDeepseek)
			delete(f.accounts.accounts[0].Credentials, "model_mapping")
			f.upstream.respond = func(*http.Request, int) (*http.Response, error) {
				return audioSpeechHandlerResponse(http.StatusOK, "application/json", []byte(tc.response)), nil
			}
			body, media := []byte(tc.request), "application/json"
			if tc.tool == "ocr" {
				body, media = deepSeekTestUpload(t, tc.tool)
			}
			rec := deepSeekToolRequest(f, tc.tool, media, body)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.Equal(t, tc.response, rec.Body.String())
			for _, charge := range f.billing.commands {
				require.Zero(t, charge.BalanceCost)
			}
			f.assertReleased(t, 0)
		})
	}
}

func TestDeepSeekToolRejectsInvalidRequestBeforeScheduling(t *testing.T) {
	f := newAudioSpeechHandlerFixture(t, service.PlatformDeepseek)
	noPurpose, media := deepSeekTestUpload(t, "asr")
	for _, tc := range []struct {
		tool, media string
		body        []byte
		status      int
	}{
		{"asr", "application/json", []byte(`{"file":"audio"}`), http.StatusBadRequest},
		{"ocr", media, noPurpose, http.StatusBadRequest},
		{"tts", "application/json", []byte(`{"text":"a","text":"replacement"}`), http.StatusBadRequest},
		{"tts", "application/json", []byte(`{"text":"` + strings.Repeat("汉", 5001) + `"}`), http.StatusBadRequest},
		{"tts", "application/json", bytes.Repeat([]byte(" "), 65537), http.StatusRequestEntityTooLarge},
		{"search", "application/json", []byte(`{"query":" "}`), http.StatusBadRequest},
		{"fetch", "application/json", []byte(`{"url":"https://user:password@example.org"}`), http.StatusBadRequest},
	} {
		rec := deepSeekToolRequest(f, tc.tool, tc.media, tc.body)
		require.Equal(t, tc.status, rec.Code, rec.Body.String())
	}
	require.Empty(t, f.upstream.requests)
	require.Empty(t, f.billing.commands)
	f.assertReleased(t, 0)
}

func TestDeepSeekTTSInterruptedStream(t *testing.T) {
	f := newAudioSpeechHandlerFixture(t, service.PlatformOpenAI)
	delete(f.accounts.accounts[0].Credentials, "model_mapping")
	f.upstream.respond = func(*http.Request, int) (*http.Response, error) {
		resp := audioSpeechHandlerResponse(http.StatusOK, "audio/wav", nil)
		resp.ContentLength = -1
		resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(bytes.Repeat(audioSpeechHandlerWAV, 5000)), iotest.ErrReader(io.ErrUnexpectedEOF)))
		return resp, nil
	}
	srv := httptest.NewServer(deepSeekTestRouter(f, "tts"))
	defer srv.Close()
	response, err := srv.Client().Post(srv.URL+"/v1/tools/tts", "application/json", strings.NewReader(`{"text":"你好"}`))
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	partial, err := io.ReadAll(response.Body)
	require.NotEmpty(t, partial)
	require.Error(t, err, "interrupted audio must not close with a clean EOF")
	require.Empty(t, f.billing.commands)
	require.Empty(t, f.usage.created)
	f.assertReleased(t, 0)
}

func deepSeekTestUpload(t *testing.T, tool string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	filename, data := "audio.wav", audioSpeechHandlerWAV
	if tool == "ocr" {
		filename, data = "document.pdf", []byte("%PDF-1.4\n")
		require.NoError(t, writer.WriteField("purpose", "text_recognition"))
	}
	part, err := writer.CreateFormFile("file", filename)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return buf.Bytes(), writer.FormDataContentType()
}

func deepSeekTestRouter(f *audioSpeechHandlerFixture, tool string) *gin.Engine {
	path := "/v1/tools/" + tool
	router := gin.New()
	router.Use(middleware.Recovery())
	router.Use(func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), f.key)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: f.key.UserID, Concurrency: 2})
	})
	router.Use(middleware.GroupModelAllowlist())
	router.Use(middleware.RejectConflictingRequestFields())
	router.POST(path, f.handler.DeepSeekTool(tool))
	return router
}

func deepSeekToolRequest(f *audioSpeechHandlerFixture, tool string, contentType string, body []byte) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/tools/"+tool, bytes.NewReader(body))
	request.Header.Set("Content-Type", contentType)
	deepSeekTestRouter(f, tool).ServeHTTP(recorder, request)
	return recorder
}
