//go:build unit

package service

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestYYVideoOfficialModels(t *testing.T) {
	for _, tc := range []struct {
		model, tier string
		seconds     int
		allowed     []string
	}{
		{"seedance-2.0", "720p", 5, []string{"480p", "720p"}},
		{"seedance-2.0-fast", "720p", 5, []string{"480p", "720p"}},
		{"seedance-2.5", "720p", 4, []string{"480p", "720p", "1080p"}},
		{"seedance-2.5-flash", "480p", 4, []string{"480p", "720p"}},
		{"kling-v4.0", "720p", 4, []string{"720p", "1080p"}},
		{"minimax-h3", "768p", 4, []string{"768p", "2k"}},
	} {
		t.Run(tc.model, func(t *testing.T) {
			require.True(t, IsYYVideoModel(tc.model))
			require.Equal(t, tc.allowed, YYVideoResolutions(tc.model))
			data, err := json.Marshal(map[string]string{"model": tc.model, "prompt": "test"})
			require.NoError(t, err)
			info, body, err := ParseYYVideoRequest("application/json; charset=utf-8", data)
			require.NoError(t, err)
			require.Equal(t, tc.tier, info.Resolution)
			require.Equal(t, tc.seconds, info.DurationSeconds)
			require.Equal(t, "video.v1", gjson.GetBytes(body, "version").String())
			require.Equal(t, "text_to_video", gjson.GetBytes(body, "operation").String())
		})
	}
	for _, tc := range []struct {
		model, extension string
		allowed          bool
	}{
		{"minimax-h3", `"resolution":"2K","duration_seconds":15,"options":{"generate_audio":false}`, true},
		{"kling-v4.0", `"resolution":"1080p","duration_seconds":30`, true},
		{"seedance-2.5-flash", `"resolution":"720p","duration_seconds":30`, true},
		{"seedance-2.0", `"duration_seconds":4`, false},
		{"seedance-2.0-fast", `"resolution":"1080p"`, false},
		{"seedance-2.5-pro", `"duration_seconds":5`, false},
		{"seedance-2.5", `"duration_seconds":31`, false},
		{"minimax-h3", `"media_inputs":[{"kind":"image","role":"first_frame","url":"https://cdn.example/a.jpg"}]`, false},
		{"kling-v4.0", `"options":{"generate_audio":false}`, false},
		{"kling-v4.0", `"media_inputs":[{"kind":"image","role":"first_frame","url":"https://cdn.example/a.jpg"},{"kind":"image","role":"reference","url":"https://cdn.example/b.jpg"}]`, false},
		{"seedance-2.5", `"media_inputs":[{"kind":"image","role":"last_frame","url":"https://cdn.example/a.jpg"}]`, false},
		{"seedance-2.5", `"duration_seconds":8,"seconds":"4"`, false},
		{"seedance-2.5", `"media_inputs":[{"kind":"video","role":"reference","url":"http://cdn.example/media"}]`, false},
	} {
		body := []byte(`{"model":"` + tc.model + `","prompt":"input",` + tc.extension + "}")
		_, _, err := ParseYYVideoRequest("application/json", body)
		if tc.allowed {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
}

func TestYYVideoNativeFieldsPreserved(t *testing.T) {
	body := []byte(`{"model":"minimax-h3","version":"video.v1","operation":"video_to_video","prompt":"猫跳舞","resolution":"2k","duration_seconds":15,"aspect_ratio":"adaptive","media_inputs":[{"kind":"image","role":"reference","url":"https://cdn.example/image.jpg","extra":{"weight":0.75}},{"kind":"video","role":"reference","url":"https://relay.example/reference-media/sha.mp4"},{"kind":"audio","role":"audio_reference","url":"https://cdn.example/sound.wav"}],"options":{"referenceVideoDurations":[2.25],"generate_audio":false,"nested":{"feature":true}},"unknown":{"precision":1234567890123456789}}`)
	info, canonical, err := ParseYYVideoRequest("application/json", body)
	require.NoError(t, err)
	require.JSONEq(t, string(body), string(canonical))
	require.Equal(t, "1234567890123456789", gjson.GetBytes(canonical, "unknown.precision").Raw)
	require.Equal(t, 15, info.DurationSeconds)
	require.Equal(t, []string{"https://cdn.example/image.jpg"}, info.InputImageURLs)
	require.Equal(t, []string{"https://relay.example/reference-media/sha.mp4"}, info.InputVideoURLs)
	seconds, size := YYVideoDimensions(canonical)
	require.Equal(t, "15", seconds)
	require.Empty(t, size)
}

func TestYYVideoSDKMultipart(t *testing.T) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, item := range [][2]string{{"model", "minimax-h3"}, {"prompt", "123"}, {"seconds", "8"}, {"resolution", "768p"}, {"options[generate_audio]", "false"}, {"options[referenceVideoDurations][]", "4.5"}, {"media_inputs[][kind]", "image"}, {"media_inputs[][role]", "reference"}, {"media_inputs[][url]", "https://cdn.example/image.jpg"}, {"media_inputs[][kind]", "video"}, {"media_inputs[][role]", "reference"}, {"media_inputs[][url]", "https://relay.example/reference-media/test.mp4"}, {"extra[nested][feature]", "true"}} {
		require.NoError(t, writer.WriteField(item[0], item[1]))
	}
	require.NoError(t, writer.Close())
	info, canonical, err := ParseYYVideoRequest(writer.FormDataContentType(), buf.Bytes())
	require.NoError(t, err)
	require.Equal(t, "123", info.Prompt)
	require.Equal(t, "video_to_video", gjson.GetBytes(canonical, "operation").String())
	require.Equal(t, "https://cdn.example/image.jpg", gjson.GetBytes(canonical, "media_inputs.0.url").String())
	require.Equal(t, "https://relay.example/reference-media/test.mp4", gjson.GetBytes(canonical, "media_inputs.1.url").String())
	require.Equal(t, gjson.False, gjson.GetBytes(canonical, "options.generate_audio").Type)
	require.Equal(t, 4.5, gjson.GetBytes(canonical, "options.referenceVideoDurations.0").Float())
	require.True(t, gjson.GetBytes(canonical, "extra.nested.feature").Bool())
	_, canonical, err = ParseYYVideoRequest("application/json", []byte(`{"model":"kling-v4.0","prompt":"clip","seconds":"6","size":"1280x720","input_reference":"https://cdn.example/image.jpg"}`))
	require.NoError(t, err)
	require.Equal(t, "image_to_video", gjson.GetBytes(canonical, "operation").String())
	require.Equal(t, "1280x720", func() string { _, size := YYVideoDimensions(canonical); return size }())
}

func TestYYFlashStandaloneAudioPreservesAutomaticOperation(t *testing.T) {
	const flash = "seedance-2.5-flash"
	audio := yyVideoMedia{Kind: "audio", Role: "audio_reference", URL: "https://cdn.example/ref.mp3"}
	image := yyVideoMedia{Kind: "image", Role: "reference", URL: "https://cdn.example/ref.png"}
	frame := image
	frame.Role = "first_frame"
	video := yyVideoMedia{Kind: "video", Role: "reference", URL: "https://cdn.example/ref.mp4"}
	for _, tc := range []struct {
		name, model                 string
		media                       []yyVideoMedia
		resolution, size, operation string
		wantTier, wantOperation     string
	}{
		{"automatic audio", flash, []yyVideoMedia{audio}, "", "", "", "480p", ""},
		{"confirmed 720p audio", flash, []yyVideoMedia{audio}, "720p", "", "", "720p", ""},
		{"explicit 480", flash, []yyVideoMedia{audio}, "480p", "", "", "480p", ""},
		{"requested SDK size", flash, []yyVideoMedia{audio}, "", "640x480", "", "480p", ""},
		{"explicit operation", flash, []yyVideoMedia{audio}, "", "", "text_to_video", "480p", "text_to_video"},
		{"no media", flash, nil, "", "", "", "480p", "text_to_video"},
		{"image and audio", flash, []yyVideoMedia{audio, image}, "", "", "", "480p", "image_to_video"},
		{"first frame and audio", flash, []yyVideoMedia{frame, audio}, "", "", "", "480p", "image_to_video"},
		{"video and audio", flash, []yyVideoMedia{audio, video}, "", "", "", "480p", "video_to_video"},
		{"other audio model", "seedance-2.5", []yyVideoMedia{audio}, "", "", "", "720p", "text_to_video"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := map[string]any{"model": tc.model, "prompt": "A landscape", "media_inputs": tc.media, "options": map[string]any{"generate_audio": false}}
			if len(tc.media) == 0 {
				delete(input, "media_inputs")
			}
			if tc.resolution != "" {
				input["resolution"] = tc.resolution
			}
			if tc.size != "" {
				input["size"] = tc.size
			}
			if tc.operation != "" {
				input["operation"] = tc.operation
			}
			body, err := json.Marshal(input)
			require.NoError(t, err)
			info, canonical, err := ParseYYVideoRequest("application/json", body)
			require.NoError(t, err)
			require.Equal(t, tc.wantTier, info.Resolution)
			up := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"id":"job"}`)}
			svc := &OpenAIGatewayService{httpUpstream: up}
			account := seedanceTestAccount()
			account.Credentials["base_url"] = "https://api.yy2img.ai"
			_, err = svc.CreateYYVideo(context.Background(), account, tc.model, canonical, "")
			require.NoError(t, err)
			sent, err := io.ReadAll(up.request.Body)
			require.NoError(t, err)
			require.Equal(t, tc.wantTier, gjson.GetBytes(sent, "resolution").String())
			op := gjson.GetBytes(sent, "operation")
			require.Equal(t, tc.wantOperation != "", op.Exists())
			require.Equal(t, tc.wantOperation, op.String())
			require.Equal(t, gjson.False, gjson.GetBytes(sent, "options.generate_audio").Type)
		})
	}
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	for _, field := range [][2]string{{"model", flash}, {"prompt", "test"}, {"media_inputs[][kind]", audio.Kind}, {"media_inputs[][role]", audio.Role}, {"media_inputs[][url]", audio.URL}} {
		require.NoError(t, writer.WriteField(field[0], field[1]))
	}
	require.NoError(t, writer.Close())
	info, canonical, err := ParseYYVideoRequest(writer.FormDataContentType(), form.Bytes())
	require.NoError(t, err)
	require.Equal(t, "480p", info.Resolution)
	require.False(t, gjson.GetBytes(canonical, "operation").Exists())
}

type flashReplayStore struct {
	SeedanceQueueTaskStore
	task *SeedanceQueueTask
}

func (s *flashReplayStore) FindReplay(context.Context, int64, int64, int64, []string) (*SeedanceQueueTask, error) {
	return s.task, nil
}

func TestYYFlashAudioIdempotencyAcrossOperationChange(t *testing.T) {
	const model = "seedance-2.5-flash"
	const raw = `{"model":"seedance-2.5-flash","prompt":"A coast","media_inputs":[{"kind":"audio","role":"audio_reference","url":"https://cdn.example/sound.mp3"}]}`
	_, automatic, err := ParseYYVideoRequest("application/json", []byte(raw))
	require.NoError(t, err)
	_, explicit, err := ParseYYVideoRequest("application/json", []byte(strings.Replace(raw, `"prompt":`, `"operation":"text_to_video","prompt":`, 1)))
	require.NoError(t, err)
	oldHash := seedancePayloadHash(model, explicit)
	store := &flashReplayStore{task: &SeedanceQueueTask{ID: "video_yy_existing", Provider: yyVideoProvider, PayloadHash: oldHash}}
	tasks := NewSeedanceQueueTasks(store, nil, nil, nil)
	defer tasks.Stop()
	key := &APIKey{ID: 1, UserID: 2, GroupID: i64p(3)}
	replay := func(body []byte, allowed bool) {
		t.Helper()
		task, err := tasks.Replay(context.Background(), key, model, body, "existing-key")
		if allowed {
			require.NoError(t, err)
			require.Same(t, store.task, task)
		} else {
			require.ErrorIs(t, err, ErrSeedanceQueueIdempotencyConflict)
		}
	}
	replay(automatic, true)
	replay(explicit, true)
	_, changed, err := ParseYYVideoRequest("application/json", []byte(strings.Replace(raw, `"prompt":`, `"resolution":"720p","prompt":`, 1)))
	require.NoError(t, err)
	replay(changed, false)
	store.task.PayloadHash = videoRequestHashes(model, explicit).current
	replay(explicit, true)
	replay(automatic, false)
	store.task.PayloadHash = videoRequestHashes(model, automatic).current
	replay(automatic, true)
	replay(explicit, false)
}

func TestYYVideoTransport(t *testing.T) {
	ctx := context.Background()
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://yy.example/proxy/v1/"
	account.Credentials["api_key"] = "yy-unit-credential"
	account.Credentials[credKeyHeaderOverrideEnabled] = true
	account.Credentials[credKeyHeaderOverrides] = map[string]any{"idempotency-key": "unsafe-replay", "x-idempotency-key": "unsafe-replay", "x-test-header": "keep"}
	src := []byte(`{"model":"site-alias","prompt":"clip","options":{"flag":false},"media_inputs":[]}`)
	up := &grokMediaContentUpstreamStub{response: grokMediaContentStatusResponse(`{"id":"job-1","status":"queued"}`)}
	s := &OpenAIGatewayService{httpUpstream: up}
	id, err := s.CreateYYVideo(ctx, account, "kling-v4.0", src, "site-id")
	require.NoError(t, err)
	require.Equal(t, "job-1", id)
	require.Equal(t, "/proxy/v1/videos", up.request.URL.Path)
	require.Equal(t, "Bearer yy-unit-credential", up.request.Header.Get("Authorization"))
	require.Empty(t, up.request.Header.Get("Idempotency-Key"))
	for name := range up.request.Header {
		require.False(t, strings.EqualFold(name, "idempotency-key") || strings.EqualFold(name, "x-idempotency-key"), "transport must not automatically replay a paid POST")
	}
	require.Nil(t, up.request.GetBody)
	data, err := io.ReadAll(up.request.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"kling-v4.0","prompt":"clip","options":{"flag":false},"media_inputs":[]}`, string(data))
	up.response = grokMediaContentStatusResponse(`{"id":"job-1","object":"video","status":"completed","progress":100,"created_at":12,"completed_at":20,"video":{"duration":6.3,"url":"https://cdn.example/result.mp4"}}`)
	st, err := s.GetYYVideoStatus(ctx, account, "kling-v4.0", id)
	require.NoError(t, err)
	require.Equal(t, 100, st.Progress)
	require.Equal(t, "completed", st.State)
	require.Equal(t, 6.3, st.OutputSeconds)
	up.response = grokMediaContentStatusResponse(`{"id":"job-1","status":"failed","error":{"code":"media_role_invalid","message":"invalid ref yy-unit-credential"}}`)
	st, err = s.GetYYVideoStatus(ctx, account, "kling-v4.0", id)
	require.NoError(t, err)
	require.Equal(t, "media_role_invalid", st.ErrorCode)
	require.NotContains(t, st.Error, "yy-unit-credential")
	up.response = grokMediaContentStatusResponse(`{"id":"not-job-1","status":"completed"}`)
	_, err = s.GetYYVideoStatus(ctx, account, "kling-v4.0", id)
	require.Error(t, err)
	up.response = grokMediaContentStatusResponse(`{"id":"job-1","status":"completed","output_seconds":true,"video":{"duration":"NaN"},"duration_seconds":15,"seconds":"15"}`)
	st, err = s.GetYYVideoStatus(ctx, account, "kling-v4.0", id)
	require.NoError(t, err)
	require.Zero(t, st.OutputSeconds)
	up.response = grokMediaContentStatusResponse(`{"status":"queued"}`)
	_, err = s.CreateYYVideo(ctx, account, "kling-v4.0", src, "id")
	require.Error(t, err)
	require.False(t, IsPermanentSeedanceQueueError(err))
	up.response = grokMediaContentStatusResponse(`{"error":{"message":"Bad media roles"}}`)
	up.response.StatusCode = 400
	_, err = s.CreateYYVideo(ctx, account, "kling-v4.0", src, "id")
	require.ErrorContains(t, err, "Bad media roles")
	require.True(t, IsPermanentSeedanceQueueError(err))
	up.response = grokMediaContentStatusResponse(`{"error":{"message":"upstream busy"}}`)
	up.response.StatusCode = 502
	_, err = s.CreateYYVideo(ctx, account, "kling-v4.0", src, "id")
	require.Error(t, err)
	require.False(t, IsPermanentSeedanceQueueError(err))
}

type yyCreateTestTransport struct {
	grokMediaContentUpstreamStub
	send func(*http.Request) (*http.Response, error)
}

func (t *yyCreateTestTransport) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	return t.send(req)
}

func TestYYCreateDiagnosticEvidence(t *testing.T) {
	acct := seedanceTestAccount()
	create := func(s *OpenAIGatewayService) (string, error) {
		return s.CreateYYVideo(context.Background(), acct, "kling-v4.0", []byte(`{"model":"kling-v4.0","prompt":"sample"}`), "")
	}
	for _, test := range []struct {
		name       string
		status     int
		body       string
		reason     string
		definitive bool
	}{
		{"missing id", 202, `{"object":"video","data":{"id":"nested-ignored"}}`, "task_id_missing", false},
		{"numeric id", 200, `{"id":42}`, "task_id_not_string", false},
		{"unsafe id", 201, `{"id":"../private.test"}`, "task_id_invalid", false},
		{"invalid json", 202, `<secret html>`, "response_invalid_json", false},
		{"not an object", 202, `["secret"]`, "response_not_object", false},
		{"oversize", 200, strings.Repeat("x", (1<<20)+1), "response_too_large", false},
		{"rate limited", 429, `{"message":"private limiter"}`, "upstream_http_error", false},
		{"auth", 401, `{"message":"private host details"}`, "upstream_http_error", true},
		{"server error", 502, `{"message":"private host details"}`, "upstream_http_error", false},
		{"redirect", 307, `{}`, "upstream_http_error", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			resp := grokMediaContentStatusResponse(test.body)
			resp.StatusCode = test.status
			s := &OpenAIGatewayService{httpUpstream: &grokMediaContentUpstreamStub{response: resp}}
			id, err := create(s)
			require.Empty(t, id)
			require.Error(t, err)
			reason, status := videoCreateDiagnostic(err)
			require.Equal(t, test.reason, reason)
			require.Equal(t, test.status, status)
			require.Equal(t, test.definitive, IsPermanentSeedanceQueueError(err))
			require.NotContains(t, err.Error(), "private.test")
		})
	}
	for _, test := range []struct {
		name         string
		transportErr error
		connected    bool
		reason       string
		definitive   bool
	}{
		{"resolution", &net.DNSError{Name: "private.test", Err: "not found"}, false, "transport_dns", true},
		{"dial", &net.OpError{Op: "dial", Err: errors.New("private.test")}, false, "transport_dial", true},
		{"tls", x509.HostnameError{Host: "private.test"}, false, "transport_tls", true},
		{"host validation", &HTTPUpstreamPreflightError{Stage: "host_validation", Cause: errors.New("private.test")}, false, "preflight_host_validation", true},
		{"client setup", &HTTPUpstreamPreflightError{Stage: "client_setup", Cause: errors.New("private.test")}, false, "preflight_client_setup", true},
		{"uncertain timeout before connection", context.DeadlineExceeded, false, "transport_timeout", false},
		{"timeout on connection", context.DeadlineExceeded, true, "transport_timeout", false},
		{"later DNS failure", &net.DNSError{Name: "private.test", Err: "not found"}, true, "transport_dns", false},
		{"unexpected EOF", io.ErrUnexpectedEOF, true, "transport_failure", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			up := &yyCreateTestTransport{send: func(req *http.Request) (*http.Response, error) {
				if test.connected {
					httptrace.ContextClientTrace(req.Context()).GotConn(httptrace.GotConnInfo{})
				}
				return nil, test.transportErr
			}}
			_, err := create(&OpenAIGatewayService{httpUpstream: up})
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private.test")
			reason, status := videoCreateDiagnostic(err)
			require.Equal(t, test.reason, reason)
			require.Zero(t, status)
			require.Equal(t, test.definitive, IsPermanentSeedanceQueueError(err))
		})
	}
	resp := grokMediaContentStatusResponse(`{"id":"job","model":"kling-v4.0","status":"queued"}`)
	s := &OpenAIGatewayService{httpUpstream: &grokMediaContentUpstreamStub{response: resp}}
	info, err := s.GetYYVideoStatus(context.Background(), acct, "kling-v4.0", "job")
	require.NoError(t, err)
	require.Equal(t, "kling-v4.0", info.Model)
}

func TestYYVideoDownloadRange(t *testing.T) {
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://yy.example"
	account.Credentials["api_key"] = "yy-unit-credential"
	redirect := grokMediaContentStatusResponse("")
	redirect.StatusCode = 302
	redirect.Header.Set("Location", "https://cdn.example/asset.mov?signature=abc")
	media := &http.Response{StatusCode: 206, Header: http.Header{"Content-Type": []string{"video/quicktime"}}, Body: io.NopCloser(strings.NewReader("bytes"))}
	up := &grokMediaContentUpstreamStub{responses: []*http.Response{redirect, media}}
	s := &OpenAIGatewayService{httpUpstream: up}
	resp, err := s.OpenYYVideoContentRange(context.Background(), account, "minimax-h3", "job-1", "bytes=0-1023")
	require.NoError(t, err)
	require.Same(t, media, resp)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, "/v1/videos/job-1/content", up.requests[0].URL.Path)
	require.Equal(t, "bytes=0-1023", up.requests[0].Header.Get("Range"))
	require.Equal(t, "bytes=0-1023", up.requests[1].Header.Get("Range"))
	require.Empty(t, up.requests[1].Header.Get("Authorization"))
	require.True(t, HTTPUpstreamPublicHostsOnly(up.requests[1].Context()))
}
