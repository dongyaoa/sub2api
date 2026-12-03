//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSeedanceQueueJSON(t *testing.T) {
	input := `{"model":"seedance-2.5-pro","prompt":"你好","seconds":"8","image_size":{"width":720,"height":1280},"ratio":"9:16","image_urls":["https://cdn.example/b","https://cdn.example/a"],"video_urls":["https://cdn.example/v"],"audios":["https://cdn.example/music"],"extra":{"enabled":false,"big":1234567890123456789}}`
	info, body, err := ParseSeedanceQueueRequest("application/json", []byte(input))
	require.NoError(t, err)
	require.Equal(t, 8, info.DurationSeconds)
	require.Equal(t, "720x1280", info.Size)
	require.Equal(t, []string{"https://cdn.example/b", "https://cdn.example/a"}, info.InputImageURLs)
	require.JSONEq(t, `{"prompt":"你好","duration":8,"image_size":{"width":720,"height":1280},"aspect_ratio":"9:16","resolution":"720p","images":["https://cdn.example/b","https://cdn.example/a"],"videos":["https://cdn.example/v"],"audios":["https://cdn.example/music"],"extra":{"enabled":false,"big":1234567890123456789}}`, string(body))
	require.Equal(t, "1234567890123456789", gjson.GetBytes(body, "extra.big").Raw)
}

func TestSeedanceQueueValidation(t *testing.T) {
	for _, tc := range []struct {
		name     string
		extra    map[string]any
		wantErr  bool
		duration int
	}{
		{"base", nil, false, 4},
		{"ordinary video", map[string]any{"videos": []string{"https://example.com/v"}}, false, 4},
		{"ordinary audio", map[string]any{"audios": []string{"https://example.com/a"}}, false, 4},
		{"quoted native duration", map[string]any{"duration": "5"}, true, 0},
		{"sync mode", map[string]any{"sync_mode": true}, true, 0},
		{"async mode", map[string]any{"sync_mode": false}, false, 4},
		{"pro video", map[string]any{"model": "seedance-2.5-pro", "video_urls": []string{"https://example.com/v"}}, false, 5},
		{"explicit short pro", map[string]any{"model": "seedance-2.5-pro", "videos": []string{"https://example.com/v"}, "duration": 4}, true, 0},
		{"duration conflict", map[string]any{"seconds": "5", "duration": 6}, true, 0},
		{"equal duration", map[string]any{"seconds": "5", "duration": 5}, false, 5},
		{"invalid duration", map[string]any{"duration": 5.25}, true, 0},
		{"outside duration", map[string]any{"duration": 31}, true, 0},
		{"tier", map[string]any{"image_size": "720P", "size": "960x960", "resolution": "720P"}, false, 4},
		{"mismatched geometry", map[string]any{"aspect_ratio": "1:1", "size": "1280x720"}, true, 0},
		{"unsupported size", map[string]any{"image_size": "1920x1080"}, true, 0},
		{"unsupported resolution", map[string]any{"resolution": "1080p"}, true, 0},
		{"unknown model", map[string]any{"model": "seedance-3.5"}, true, 0},
		{"model path", map[string]any{"model": "seedance-2.5/other"}, true, 0},
		{"reference conflict", map[string]any{"image_urls": []string{"https://example.com/a"}, "images": []string{"https://example.com/b"}}, true, 0},
		{"file URL", map[string]any{"image_urls": []string{"file:///a"}}, true, 0},
		{"null references", map[string]any{"images": nil}, true, 0},
		{"long unicode", map[string]any{"prompt": strings.Repeat("猫", 20001)}, true, 0},
		{"max unicode", map[string]any{"prompt": strings.Repeat("猫", 20000)}, false, 4},
		{"too many video", map[string]any{"videos": seedanceTestRefs(11)}, true, 0},
		{"too many total", map[string]any{"images": seedanceTestRefs(30), "audios": seedanceTestRefs(1)}, true, 0},
		{"pro many images", map[string]any{"model": "seedance-2.5-pro", "images": seedanceTestRefs(10)}, false, 5},
		{"pro nine images", map[string]any{"model": "seedance-2.5-pro", "images": seedanceTestRefs(9)}, false, 4},
		{"pro audio only", map[string]any{"model": "seedance-2.5-pro", "audios": seedanceTestRefs(1)}, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := map[string]any{"model": "seedance-2.5", "prompt": "test"}
			for k, v := range tc.extra {
				f[k] = v
			}
			data, err := json.Marshal(f)
			require.NoError(t, err)
			info, _, err := ParseSeedanceQueueRequest("application/json; charset=utf-8", data)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.duration, info.DurationSeconds)
		})
	}
}

func seedanceTestRefs(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "https://cdn.example/test"
	}
	return out
}

func TestSeedanceQueueMultipart(t *testing.T) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, entry := range [][2]string{{"model", "seedance-2.5"}, {"prompt", "123"}, {"seconds", "8"}, {"size", "960x960"}, {"images[]", "https://cdn.example/1"}, {"images[]", "https://cdn.example/2"}, {"future", "{\"tag\":true}"}} {
		require.NoError(t, w.WriteField(entry[0], entry[1]))
	}
	require.NoError(t, w.Close())
	info, body, err := ParseSeedanceQueueRequest(w.FormDataContentType(), buf.Bytes())
	require.NoError(t, err)
	require.Equal(t, "123", info.Prompt)
	require.Equal(t, []string{"https://cdn.example/1", "https://cdn.example/2"}, info.InputImageURLs)
	require.Equal(t, 8, info.DurationSeconds)
	require.Equal(t, "1:1", info.AspectRatio)
	require.Equal(t, "960x960", gjson.GetBytes(body, "image_size").String())
	require.True(t, gjson.GetBytes(body, "future.tag").Bool())

	buf.Reset()
	w = multipart.NewWriter(&buf)
	for _, entry := range [][2]string{{"model", "seedance-2.5"}, {"prompt", "test"}, {"duration", "9"}, {"image_size[width]", "834"}, {"image_size[height]", "1112"}, {"image_urls[1]", "https://example.com/b"}, {"image_urls[0]", "https://example.com/a"}} {
		require.NoError(t, w.WriteField(entry[0], entry[1]))
	}
	require.NoError(t, w.Close())
	info, body, err = ParseSeedanceQueueRequest(w.FormDataContentType(), buf.Bytes())
	require.NoError(t, err)
	require.Equal(t, "3:4", info.AspectRatio)
	require.Equal(t, int64(834), gjson.GetBytes(body, "image_size.width").Int())
	require.Equal(t, []string{"https://example.com/a", "https://example.com/b"}, info.InputImageURLs)

	buf.Reset()
	w = multipart.NewWriter(&buf)
	_, err = w.CreateFormFile("input_reference", "input.png")
	require.NoError(t, err)
	require.NoError(t, w.Close())
	_, _, err = ParseSeedanceQueueRequest(w.FormDataContentType(), buf.Bytes())
	require.ErrorContains(t, err, "HTTP(S) URLs")
}

func TestSeedanceQueueTransport(t *testing.T) {
	ctx := context.Background()
	acct := seedanceTestAccount()
	acct.Credentials["base_url"] = "https://queue.example/proxy/v1/"
	acct.Credentials[credKeyHeaderOverrideEnabled] = true
	acct.Credentials[credKeyHeaderOverrides] = map[string]any{"idempotency-key": "incorrect-account-wide-key"}
	binary := io.NopCloser(strings.NewReader("test video"))
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{
		grokMediaContentStatusResponse(`{"request_id":"job-1"}`),
		grokMediaContentStatusResponse(`{"request_id":"job-1","status":"IN_PROGRESS"}`),
		grokMediaContentStatusResponse(`{"status":"COMPLETED"}`),
		grokMediaContentStatusResponse(`{"video":{"url":"https://cdn.example/video.mp4"}}`),
		{StatusCode: 200, Body: binary, Header: http.Header{"Content-Type": []string{"video/mp4"}}},
	}}
	s := &OpenAIGatewayService{httpUpstream: up}
	id, err := s.CreateSeedanceQueue(ctx, acct, "seedance-2.5-pro", []byte(`{"prompt":"test"}`), "stable-key")
	require.NoError(t, err)
	require.Equal(t, "job-1", id)
	require.Equal(t, "https://queue.example/proxy/queue/submit/seedance-2.5-pro", up.request.URL.String())
	require.Equal(t, "Key ark-secret", up.request.Header.Get("Authorization"))
	require.Equal(t, "stable-key", up.request.Header.Get("Idempotency-Key"))
	require.True(t, HTTPUpstreamRedirectsDisabled(up.request.Context()))
	st, err := s.GetSeedanceQueueStatus(ctx, acct, "seedance-2.5-pro", id)
	require.NoError(t, err)
	require.Equal(t, "in_progress", st.State)
	require.Equal(t, "/proxy/queue/status/seedance-2.5-pro/job-1", up.request.URL.Path)
	st, err = s.GetSeedanceQueueStatus(ctx, acct, "seedance-2.5-pro", id)
	require.NoError(t, err)
	require.Equal(t, "completed", st.State)
	require.Equal(t, "/proxy/queue/response/seedance-2.5-pro/job-1", up.request.URL.Path)
	res, err := s.OpenSeedanceQueueContent(ctx, acct, "seedance-2.5-pro", id)
	require.NoError(t, err)
	require.Equal(t, "/proxy/queue/content/seedance-2.5-pro/job-1", up.request.URL.Path)
	content, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, "test video", string(content))
	require.NoError(t, res.Body.Close())
	_, err = s.GetSeedanceQueueStatus(ctx, acct, "seedance-2.5", "../other")
	require.Error(t, err)
	require.Len(t, up.requests, 5)
}

func TestSeedanceQueueTransportFailures(t *testing.T) {
	acct := seedanceTestAccount()
	up := &grokMediaContentUpstreamStub{}
	s := &OpenAIGatewayService{httpUpstream: up}
	for _, code := range []int{400, 401, 403, 408, 429, 500, 503, 307} {
		resp := grokMediaContentStatusResponse("private diagnostic including ark-secret")
		resp.StatusCode = code
		up.response = resp
		_, err := s.CreateSeedanceQueue(context.Background(), acct, "seedance-2.5", nil, "key")
		require.Error(t, err)
		require.NotContains(t, err.Error(), "ark-secret")
		require.Equal(t, code == 400 || code == 401 || code == 403, IsPermanentSeedanceQueueError(err))
	}
	up.response = grokMediaContentStatusResponse(`{"status":"FAILED","error":{"message":"invalid reference ark-secret"}}`)
	st, err := s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.NoError(t, err)
	require.Equal(t, "failed", st.State)
	require.Equal(t, "invalid reference [redacted]", st.Error)
	up.response = grokMediaContentStatusResponse(`{"status":"UNKNOWN"}`)
	_, err = s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.Error(t, err)
	up.response = grokMediaContentStatusResponse(`{"request_id":"another-job","status":"COMPLETED"}`)
	_, err = s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.Error(t, err)
	up.response = grokMediaContentStatusResponse(`{"status":"COMPLETED","result":{"error":{"message":"reference blocked"}}}`)
	st, err = s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.NoError(t, err)
	require.Equal(t, SeedanceQueueStatus{State: "failed", Error: "reference blocked"}, st)
	up.responses = []*http.Response{grokMediaContentStatusResponse(`{"status":"COMPLETED"}`), grokMediaContentStatusResponse(`{"video":null}`)}
	st, err = s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.NoError(t, err)
	require.Equal(t, "failed", st.State)
	up.response = grokMediaContentStatusResponse(`{"status":"COMPLETED","result":{"video":{"url":"https://cdn.example/out.mp4"}}}`)
	st, err = s.GetSeedanceQueueStatus(context.Background(), acct, "seedance-2.5", "job")
	require.NoError(t, err)
	require.Equal(t, "completed", st.State)
	require.Equal(t, "/api/v3/queue/status/seedance-2.5/job", up.request.URL.Path)
	up.response = grokMediaContentStatusResponse(`{"detail":[{"msg":"reference videos exceed 30 seconds; ark-secret"}]}`)
	up.response.StatusCode = 422
	_, err = s.CreateSeedanceQueue(context.Background(), acct, "seedance-2.5", nil, "key")
	require.ErrorContains(t, err, "exceed 30 seconds")
	require.NotContains(t, err.Error(), "ark-secret")
}

func TestSeedanceQueueContentRedirect(t *testing.T) {
	account := seedanceTestAccount()
	account.Credentials[credKeyHeaderOverrideEnabled] = true
	account.Credentials[credKeyHeaderOverrides] = map[string]any{"x-private-vendor-key": "metadata-secret"}
	redirect := func(location string) *http.Response {
		resp := grokMediaContentStatusResponse("")
		resp.StatusCode = http.StatusFound
		resp.Header.Set("Location", location)
		return resp
	}
	video := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"video/mp4"}}, Body: io.NopCloser(strings.NewReader("video"))}
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{redirect("https://cdn.example/asset?signature=abc"), redirect("/final?signature=def"), video}}
	s := &OpenAIGatewayService{httpUpstream: up}
	ctx := context.Background()
	res, err := s.OpenSeedanceQueueContent(ctx, account, "seedance-2.5", "job")
	require.NoError(t, err)
	require.Same(t, video, res)
	require.NoError(t, res.Body.Close())
	require.Len(t, up.requests, 3)
	require.Equal(t, "Key ark-secret", up.requests[0].Header.Get("Authorization"))
	require.Equal(t, "/final?signature=def", up.requests[2].URL.RequestURI())
	for _, req := range up.requests[1:] {
		require.Equal(t, http.Header{"Accept": []string{"video/mp4, application/octet-stream"}}, req.Header)
		require.True(t, HTTPUpstreamPublicHostsOnly(req.Context()))
		require.True(t, HTTPUpstreamRedirectsDisabled(req.Context()))
	}
	for _, location := range []string{"https://127.0.0.1/private", "https://169.254.169.254/metadata", "https://[::1]/private", "https://test.localhost/path", "http://cdn.example/file", "https://account:password@cdn.example/file", ""} {
		up.requests = nil
		up.responses = []*http.Response{redirect(location)}
		_, err = s.OpenSeedanceQueueContent(ctx, account, "seedance-2.5", "job")
		require.ErrorContains(t, err, "redirect")
		require.Len(t, up.requests, 1)
	}
	up.requests = nil
	for range 6 {
		up.responses = append(up.responses, redirect("https://cdn.example/loop"))
	}
	_, err = s.OpenSeedanceQueueContent(ctx, account, "seedance-2.5", "job")
	require.ErrorContains(t, err, "Too many")
	require.Len(t, up.requests, 6)
	up.requests = nil
	up.responses = []*http.Response{redirect("https://cdn.example/job")}
	_, err = s.GetSeedanceQueueStatus(ctx, account, "seedance-2.5", "job")
	require.ErrorContains(t, err, "302")
	require.Len(t, up.requests, 1)
}

func TestSeedanceQueueConfigurationErrors(t *testing.T) {
	ctx := context.Background()
	up := &grokMediaContentUpstreamStub{}
	s := &OpenAIGatewayService{httpUpstream: up}
	account := seedanceTestAccount()
	account.Credentials["api_key"] = ""
	_, err := s.CreateSeedanceQueue(ctx, account, "seedance-2.5", nil, "key")
	require.True(t, IsPermanentSeedanceQueueError(err))
	_, err = s.GetSeedanceQueueStatus(ctx, account, "seedance-2.5", "job")
	require.Error(t, err)
	require.False(t, IsPermanentSeedanceQueueError(err))
	require.Empty(t, up.requests)
	account.Credentials["api_key"] = "upstream-credential"
	up.response = grokMediaContentStatusResponse("")
	up.response.StatusCode = http.StatusUnauthorized
	_, err = s.GetSeedanceQueueStatus(ctx, account, "seedance-2.5", "job")
	require.Error(t, err)
	require.False(t, IsPermanentSeedanceQueueError(err))
}
