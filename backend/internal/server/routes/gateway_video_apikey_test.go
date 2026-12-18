package routes

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func apiKeyVideoRouteAccount(id int64, priority int) service.Account {
	return service.Account{
		ID: id, Name: fmt.Sprintf("video-%d", id), Platform: service.PlatformOpenAI,
		Type: service.AccountTypeAPIKey, Status: service.StatusActive,
		Schedulable: true, Concurrency: 4, Priority: priority,
		Credentials: map[string]any{
			"api_key":  fmt.Sprintf("upstream-key-%d", id),
			"base_url": fmt.Sprintf("https://video-%d.example/v1", id),
		},
		Extra:         map[string]any{service.OpenAIVideoReadForwardExtraKey: true},
		GroupIDs:      []int64{7100},
		AccountGroups: []service.AccountGroup{{AccountID: id, GroupID: 7100, Priority: priority}},
	}
}

func apiKeyVideoReply(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// The local OAuth bridge is off. Each upstream has a different origin and key.
// The file counter lets tests distinguish cache hits from a new upload.
func newAPIKeyVideoRouteHarness(t *testing.T, override func(int64, *http.Request) *http.Response) *videoRouteHarness {
	t.Helper()
	h := newVideoRouteHarness(t, false, service.PlatformOpenAI, []service.Account{
		apiKeyVideoRouteAccount(601, 1), apiKeyVideoRouteAccount(602, 2),
	})
	var files, responses atomic.Int32
	h.upstream.customReply = func(id int64, req *http.Request, data []byte) *http.Response {
		if req.URL.Host != fmt.Sprintf("video-%d.example", id) ||
			req.Header.Get("Authorization") != fmt.Sprintf("Bearer upstream-key-%d", id) {
			return apiKeyVideoReply(401, `{"error":{"message":"wrong origin or credential"}}`)
		}
		if override != nil {
			if resp := override(id, req); resp != nil {
				return resp
			}
		}
		switch {
		case req.Method == http.MethodPost && req.URL.Path == "/v1/files":
			if !bytes.Contains(data, routeTestMP4Bytes()) || !bytes.Contains(data, []byte("user_data")) {
				return apiKeyVideoReply(400, `{"error":{"message":"missing MP4 or purpose"}}`)
			}
			return apiKeyVideoReply(200, fmt.Sprintf(`{"id":"file-%d-%d","object":"file","purpose":"user_data","status":"processed"}`, id, files.Add(1)))
		case req.Method == http.MethodPost && req.URL.Path == "/v1/responses":
			return apiKeyVideoReply(200, fmt.Sprintf(`{
				"id":"resp_%d","object":"response","status":"completed","model":"gpt-5.4",
				"output":[
					{"id":"vrc_1","type":"video_read_call","call_id":"call_1","status":"completed","execution":"server","start_seconds":0,"end_seconds":1,"modalities":["frames"]},
					{"id":"msg_1","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"Video verified."}]}
				],
				"usage":{"input_tokens":130,"output_tokens":25,"total_tokens":155}
			}`, responses.Add(1)))
		case req.Method == http.MethodDelete && strings.HasPrefix(req.URL.Path, "/v1/files/"):
			return apiKeyVideoReply(200, `{"deleted":true}`)
		default:
			return apiKeyVideoReply(400, `{"error":{"message":"unexpected endpoint"}}`)
		}
	}
	return h
}

func stageAPIKeyVideo(t *testing.T, h *videoRouteHarness) string {
	t.Helper()
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, buildMultipartMP4Request(t, "/v1/files", "sk-video-alice", routeTestMP4Bytes()))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	fileID := gjson.GetBytes(w.Body.Bytes(), "id").String()
	require.NotEmpty(t, fileID)
	require.Empty(t, h.upstream.snapshot(), "staging must not choose an upstream before model selection")
	return fileID
}

func apiKeyVideoRequest(h *videoRouteHarness, caller, fileID, method string) *httptest.ResponseRecorder {
	var req *http.Request
	if method == http.MethodDelete {
		req = httptest.NewRequest(method, "/v1/files/"+fileID, nil)
	} else {
		req = httptest.NewRequest(method, "/v1/responses", strings.NewReader(`{
			"model":"gpt-5.4","stream":false,
			"tools":[{"type":"video_read","execution":"server"}],
			"input":[{"type":"message","role":"user","content":[
				{"type":"input_text","text":"Verify frames."},
				{"type":"input_video_reference","execution":"server","file_id":"`+fileID+`"}
			]}]
		}`))
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer sk-video-"+caller)
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

// Compare the exact upload/inference order, excluding asynchronous cleanup.
func apiKeyVideoPOSTs(t *testing.T, h *videoRouteHarness) []string {
	t.Helper()
	var calls []string
	for _, c := range h.upstream.snapshot() {
		if c.method == http.MethodDelete {
			continue
		}
		require.Equal(t, http.MethodPost, c.method)
		base := fmt.Sprintf("https://video-%d.example/v1", c.accountID)
		if c.url == base+"/files" {
			calls = append(calls, fmt.Sprintf("%d upload", c.accountID))
			continue
		}
		require.Equal(t, base+"/responses", c.url)
		require.Equal(t, "video_read", gjson.GetBytes(c.body, "tools.0.type").String())
		require.Equal(t, "server", gjson.GetBytes(c.body, "tools.0.execution").String())
		require.False(t, gjson.GetBytes(c.body, "stream").Bool())
		id := gjson.GetBytes(c.body, "input.0.content.1.file_id").String()
		calls = append(calls, fmt.Sprintf("%d read %s", c.accountID, id))
	}
	return calls
}

func TestGatewayVideoReadAPIKeyBindingAndCleanup(t *testing.T) {
	h := newAPIKeyVideoRouteHarness(t, nil)
	fileID := stageAPIKeyVideo(t, h)
	require.Equal(t, 404, apiKeyVideoRequest(h, "bob", fileID, http.MethodPost).Code)
	require.Equal(t, 404, apiKeyVideoRequest(h, "bob", fileID, http.MethodDelete).Code)
	require.Empty(t, h.upstream.snapshot())

	// Start two cold reads together. They share the upload, not the inference.
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	var results [2]*httptest.ResponseRecorder
	for i := range results {
		ready.Add(1)
		done.Go(func() {
			ready.Done()
			<-start
			results[i] = apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
	for _, w := range results {
		require.Equal(t, 200, w.Code, w.Body.String())
		require.Equal(t, "Video verified.", gjson.GetBytes(w.Body.Bytes(), "output.1.content.0.text").String())
		require.Equal(t, int64(155), gjson.GetBytes(w.Body.Bytes(), "usage.total_tokens").Int())
	}
	require.Equal(t, []string{"601 upload", "601 read file-601-1", "601 read file-601-1"}, apiKeyVideoPOSTs(t, h))

	// A fresh selection would now prefer 602, but this file belongs to 601.
	h.accountRepo.mu.Lock()
	h.accountRepo.accounts = []service.Account{apiKeyVideoRouteAccount(601, 2), apiKeyVideoRouteAccount(602, 1)}
	h.accountRepo.mu.Unlock()
	w := apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, []string{"601 upload", "601 read file-601-1", "601 read file-601-1", "601 read file-601-1"}, apiKeyVideoPOSTs(t, h))
	require.Equal(t, 404, apiKeyVideoRequest(h, "bob", fileID, http.MethodDelete).Code)
	require.Len(t, h.upstream.snapshot(), 4)
	require.Equal(t, 200, apiKeyVideoRequest(h, "alice", fileID, http.MethodDelete).Code)
	require.Eventually(t, func() bool { return len(h.upstream.snapshot()) >= 5 }, 3*time.Second, 10*time.Millisecond)
	require.Equal(t, 404, apiKeyVideoRequest(h, "alice", fileID, http.MethodPost).Code)
	calls := h.upstream.snapshot()
	require.Len(t, calls, 5)
	require.Equal(t, http.MethodDelete, calls[4].method)
	require.Equal(t, int64(601), calls[4].accountID)
	require.Equal(t, "https://video-601.example/v1/files/file-601-1", calls[4].url)
}

// Exercise two actual gateway routers in process. Only ChatGPT's external
// upload, MCP and inference endpoints are simulated by the OAuth harness.
func TestGatewayVideoReadAPIKeyToOAuthSub2API(t *testing.T) {
	remote := newVideoRouteHarness(t, true, service.PlatformOpenAI, []service.Account{newOAuthVideoTestAccount(701, 1, nil)})
	key := apiKeyVideoRouteAccount(601, 1)
	key.Credentials["api_key"] = "sk-video-bob"
	local := newVideoRouteHarness(t, false, service.PlatformOpenAI, []service.Account{key})
	deleted := make(chan int, 1)
	local.upstream.customReply = func(_ int64, req *http.Request, data []byte) *http.Response {
		r := httptest.NewRequestWithContext(req.Context(), req.Method, req.URL.RequestURI(), bytes.NewReader(data))
		r.Header = req.Header.Clone()
		w := httptest.NewRecorder()
		remote.router.ServeHTTP(w, r)
		if req.Method == http.MethodDelete {
			deleted <- w.Code
		}
		return w.Result()
	}
	id := stageAPIKeyVideo(t, local)
	w := apiKeyVideoRequest(local, "alice", id, http.MethodPost)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "Video verified on account 701", gjson.GetBytes(w.Body.Bytes(), "output.1.content.0.text").String())
	require.Equal(t, int64(130), gjson.GetBytes(w.Body.Bytes(), "usage.input_tokens").Int())
	require.Equal(t, int64(25), gjson.GetBytes(w.Body.Bytes(), "usage.output_tokens").Int())
	calls := local.upstream.snapshot()
	require.Len(t, calls, 2)
	remoteID := gjson.GetBytes(calls[1].body, "input.0.content.1.file_id").String()
	require.NotEmpty(t, remoteID)
	require.NotEqual(t, id, remoteID)
	require.Equal(t, 200, apiKeyVideoRequest(local, "alice", id, http.MethodDelete).Code)
	select {
	case code := <-deleted:
		require.Equal(t, 200, code)
	case <-time.After(3 * time.Second):
		t.Fatal("upstream did not receive DELETE")
	}
}

func TestGatewayVideoReadAPIKeyNoSilentSwitch(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*service.Account)
		code   int
	}{
		{"owner disabled", func(a *service.Account) { a.Extra[service.OpenAIVideoReadForwardExtraKey] = false }, 503},
		{"key rotated", func(a *service.Account) { a.Credentials["api_key"] = "replacement" }, 409},
		{"endpoint changed", func(a *service.Account) { a.Credentials["base_url"] = "https://replacement.example" }, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAPIKeyVideoRouteHarness(t, nil)
			id := stageAPIKeyVideo(t, h)
			defer apiKeyVideoRequest(h, "alice", id, http.MethodDelete)
			require.Equal(t, 200, apiKeyVideoRequest(h, "alice", id, http.MethodPost).Code)
			owner := apiKeyVideoRouteAccount(601, 1)
			tc.change(&owner)
			h.accountRepo.mu.Lock()
			h.accountRepo.accounts[0] = owner
			h.accountRepo.mu.Unlock()
			w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
			require.Equal(t, tc.code, w.Code, w.Body.String())
			require.Equal(t, []string{"601 upload", "601 read file-601-1"}, apiKeyVideoPOSTs(t, h))
		})
	}
}

func TestGatewayVideoReadAPIKeyDisabledAfterStaging(t *testing.T) {
	h := newAPIKeyVideoRouteHarness(t, nil)
	id := stageAPIKeyVideo(t, h)
	defer apiKeyVideoRequest(h, "alice", id, http.MethodDelete)
	ordinary := apiKeyVideoRouteAccount(601, 1)
	ordinary.Extra = nil
	h.accountRepo.mu.Lock()
	h.accountRepo.accounts = []service.Account{ordinary}
	h.accountRepo.mu.Unlock()
	h.openAIGateway.InvalidateVideoOptInCache()
	w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
	require.Equal(t, 503, w.Code, w.Body.String())
	require.Empty(t, h.upstream.snapshot())
}

func TestGatewayVideoReadAPIKeyModelMapping(t *testing.T) {
	h := newAPIKeyVideoRouteHarness(t, nil)
	mapped := apiKeyVideoRouteAccount(601, 1)
	mapped.Credentials["model_mapping"] = map[string]any{"gpt-5.4": "gpt-5.4-video"}
	h.accountRepo.accounts = []service.Account{mapped}
	next := h.upstream.customReply
	h.upstream.customReply = func(id int64, req *http.Request, body []byte) *http.Response {
		if req.URL.Path == "/v1/responses" {
			require.Equal(t, "gpt-5.4-video", gjson.GetBytes(body, "model").String())
			return apiKeyVideoReply(200, `{"id":"resp_mapped","model":"gpt-5.4-video","status":"completed","output":[
				{"type":"video_read_call","status":"completed","execution":"server"},
				{"type":"message","content":[{"type":"output_text","text":"done"}]}],
				"usage":{"input_tokens":105,"output_tokens":5,"total_tokens":110}}`)
		}
		return next(id, req, body)
	}
	id := stageAPIKeyVideo(t, h)
	defer apiKeyVideoRequest(h, "alice", id, http.MethodDelete)
	w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "gpt-5.4", gjson.GetBytes(w.Body.Bytes(), "model").String())
}

func TestGatewayVideoReadAPIKeyRejectsUnusableResponse(t *testing.T) {
	for _, payload := range []string{
		`{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"text only"}]}],"usage":{"input_tokens":10}}`,
		`{"status":"completed","output":[{"type":"video_read_call","execution":"server","status":"completed"}],"usage":{"input_tokens":10}}`,
		`{"status":"completed","output":[{"type":"video_read_call","execution":"server","status":"completed"},{"type":"message","content":[{"type":"output_text","text":"no usage"}]}]}`,
	} {
		h := newAPIKeyVideoRouteHarness(t, func(_ int64, req *http.Request) *http.Response {
			if req.URL.Path == "/v1/responses" {
				return apiKeyVideoReply(200, payload)
			}
			return nil
		})
		id := stageAPIKeyVideo(t, h)
		w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
		require.Equal(t, 502, w.Code, w.Body.String())
		require.Equal(t, []string{"601 upload", "601 read file-601-1"}, apiKeyVideoPOSTs(t, h))
		require.Equal(t, 200, apiKeyVideoRequest(h, "alice", id, http.MethodDelete).Code)
	}
}

func TestGatewayVideoReadAPIKeyFailover(t *testing.T) {
	t.Run("explicit upload rejection can switch and then binds the second upstream", func(t *testing.T) {
		h := newAPIKeyVideoRouteHarness(t, func(id int64, r *http.Request) *http.Response {
			if id == 601 && r.URL.Path == "/v1/files" {
				return apiKeyVideoReply(503, `{"error":{"type":"server_error","code":"video_storage_full","message":"Temporary video storage is full"}}`)
			}
			return nil
		})
		fileID := stageAPIKeyVideo(t, h)
		defer apiKeyVideoRequest(h, "alice", fileID, http.MethodDelete)
		for range 2 {
			w := apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
			require.Equal(t, 200, w.Code, w.Body.String())
		}
		require.Equal(t, []string{"601 upload", "602 upload", "602 read file-602-1", "602 read file-602-1"}, apiKeyVideoPOSTs(t, h))
	})

	for _, status := range []int{500, 502, 503, 504} {
		t.Run(fmt.Sprintf("ambiguous upload %d does not switch", status), func(t *testing.T) {
			h := newAPIKeyVideoRouteHarness(t, func(_ int64, r *http.Request) *http.Response {
				if r.URL.Path == "/v1/files" {
					return apiKeyVideoReply(status, `{"error":{"message":"gateway error"}}`)
				}
				return nil
			})
			id := stageAPIKeyVideo(t, h)
			defer apiKeyVideoRequest(h, "alice", id, http.MethodDelete)
			require.Equal(t, 502, apiKeyVideoRequest(h, "alice", id, http.MethodPost).Code)
			require.Equal(t, []string{"601 upload"}, apiKeyVideoPOSTs(t, h))
		})
	}
	const missing = `{"error":{"type":"invalid_request_error","message":"Video file not found"}}`
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		cached     bool
		reupload   bool
		rejectNext bool
	}{
		{"ambiguous inference failure never replays", 502, `{"error":{"message":"upstream failed"}}`, false, false, false},
		{"fresh ID missing never replays", 404, missing, false, false, false},
		{"unrelated 404 never replays", 404, `{"error":{"type":"invalid_request_error","message":"Model not found"}}`, true, false, false},
		{"different error type never replays", 404, `{"error":{"type":"server_error","message":"Video file not found"}}`, true, false, false},
		{"cached ID missing refreshes once on the same upstream", 404, missing, true, true, false},
		{"second missing ID stops", 404, missing, true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var reads atomic.Int32
			h := newAPIKeyVideoRouteHarness(t, func(_ int64, r *http.Request) *http.Response {
				if r.URL.Path != "/v1/responses" {
					return nil
				}
				n := reads.Add(1)
				if tc.cached && n == 1 {
					return nil
				}
				if tc.reupload && !tc.rejectNext && n == 3 {
					return nil
				}
				return apiKeyVideoReply(tc.status, tc.body)
			})
			fileID := stageAPIKeyVideo(t, h)
			defer apiKeyVideoRequest(h, "alice", fileID, http.MethodDelete)
			want := []string{"601 upload", "601 read file-601-1"}
			if tc.cached {
				first := apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
				require.Equal(t, 200, first.Code, first.Body.String())
				want = append(want, "601 read file-601-1")
			}
			w := apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
			if tc.reupload {
				want = append(want, "601 upload", "601 read file-601-2")
			}
			if tc.reupload && !tc.rejectNext {
				require.Equal(t, 200, w.Code, w.Body.String())
			} else if tc.status == 502 {
				require.Equal(t, 502, w.Code, w.Body.String())
			} else {
				require.GreaterOrEqual(t, w.Code, 400, w.Body.String())
			}
			require.Equal(t, want, apiKeyVideoPOSTs(t, h))
			if tc.rejectNext {
				w = apiKeyVideoRequest(h, "alice", fileID, http.MethodPost)
				require.Equal(t, 502, w.Code)
				require.Contains(t, w.Body.String(), "same upstream instance")
				require.Equal(t, append(want, "601 read file-601-2"), apiKeyVideoPOSTs(t, h))
			}
		})
	}
}
