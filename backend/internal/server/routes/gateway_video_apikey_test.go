package routes

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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
		Extra:         map[string]any{service.CodexVideoReadBridgeExtraKey: true},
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

func TestGatewayVideoReadAPIKeySoftAffinityAndRequestCleanup(t *testing.T) {
	h := newAPIKeyVideoRouteHarness(t, nil)
	id := stageAPIKeyVideo(t, h)
	ask := func(account int64, seq int) {
		t.Helper()
		w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		calls := h.upstream.snapshot()
		require.Len(t, calls, seq*3)
		trip := calls[len(calls)-3:]
		base := fmt.Sprintf("https://video-%d.example/v1", account)
		remote := fmt.Sprintf("file-%d-%d", account, seq)
		for _, call := range trip {
			require.Equal(t, account, call.accountID)
		}
		require.Equal(t, base+"/files", trip[0].url)
		require.Equal(t, base+"/responses", trip[1].url)
		require.Equal(t, remote, gjson.GetBytes(trip[1].body, "input.0.content.1.file_id").String())
		require.Equal(t, http.MethodDelete, trip[2].method)
		require.Equal(t, base+"/files/"+remote, trip[2].url)
	}
	setPool := func(a ...service.Account) {
		h.accountRepo.mu.Lock()
		h.accountRepo.accounts = a
		h.accountRepo.mu.Unlock()
		h.openAIGateway.InvalidateVideoOptInCache()
	}
	ask(601, 1)
	setPool(apiKeyVideoRouteAccount(601, 9), apiKeyVideoRouteAccount(602, 1))
	ask(601, 2)
	disabled := apiKeyVideoRouteAccount(601, 1)
	disabled.Extra[service.CodexVideoReadBridgeExtraKey] = false
	setPool(disabled, apiKeyVideoRouteAccount(602, 2))
	ask(602, 3)
	require.Equal(t, http.StatusOK, apiKeyVideoRequest(h, "alice", id, http.MethodDelete).Code)
	require.Len(t, h.upstream.snapshot(), 9)
}

func TestGatewayVideoReadAPIKeySmartFailover(t *testing.T) {
	for _, tc := range []struct {
		name, path   string
		code         int
		body         string
		want         int
		wantAccounts []int64
	}{
		{"403 policy type", "/v1/files", 403, `{"error":{"type":"content_policy_violation"}}`, 403, []int64{601}},
		{"403 policy code", "/v1/files", 403, `{"error":{"type":"invalid_request_error","code":"content_policy_violation"}}`, 403, []int64{601}},
		{"wrapped policy", "/v1/files", 502, `{"error":{"code":"content_policy_violation"}}`, 403, []int64{601}},
		{"payload too large", "/v1/files", 413, `{"error":{}}`, 413, []int64{601}},
		{"files unsupported", "/v1/files", 404, `{"error":{}}`, 200, []int64{601, 602, 602, 602}},
		{"upload failure", "/v1/files", 502, `{"error":{"message":"bad gateway"}}`, 200, []int64{601, 602, 602, 602}},
		{"staging full", "/v1/files", 503, `{"error":{"code":"video_storage_full"}}`, 200, []int64{601, 602, 602, 602}},
		{"inference rate limited", "/v1/responses", 429, `{"error":{"message":"rate limited"}}`, 429, []int64{601, 601, 601}},
		{"inference ambiguous", "/v1/responses", 502, `{"error":{"message":"bad gateway"}}`, 502, []int64{601, 601, 601}},
		{"inference policy", "/v1/responses", 403, `{"error":{"type":"content_policy_violation"}}`, 403, []int64{601, 601, 601}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAPIKeyVideoRouteHarness(t, func(id int64, r *http.Request) *http.Response {
				if id == 601 && r.Method == http.MethodPost && r.URL.Path == tc.path {
					return apiKeyVideoReply(tc.code, tc.body)
				}
				return nil
			})
			off := apiKeyVideoRouteAccount(600, 0)
			off.Extra = nil
			h.accountRepo.accounts = append([]service.Account{off}, h.accountRepo.accounts...)
			id := stageAPIKeyVideo(t, h)
			defer apiKeyVideoRequest(h, "alice", id, http.MethodDelete)
			w := apiKeyVideoRequest(h, "alice", id, http.MethodPost)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			calls := h.upstream.snapshot()
			var ids []int64
			for _, call := range calls {
				ids = append(ids, call.accountID)
			}
			require.Equal(t, tc.wantAccounts, ids)
			if len(calls) > 1 {
				require.Equal(t, http.MethodDelete, calls[len(calls)-1].method)
			}
		})
	}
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
