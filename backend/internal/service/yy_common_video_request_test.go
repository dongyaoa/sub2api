//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestYYCommonVideoProtocolIsolation(t *testing.T) {
	for _, tc := range []struct {
		model, res string
		seconds    int
		durations  []int
	}{
		{"muse-video", "720p", 10, []int{5, 10}},
		{"muse-video-60s", "720p", 5, []int{5, 10, 15, 20, 30, 40, 50, 60}},
		{"magi-2", "1080p", 5, []int{4, 12, 13, 25}},
	} {
		t.Run(tc.model, func(t *testing.T) {
			require.True(t, IsYYCommonVideoModel(tc.model))
			require.False(t, IsYYVideoModel(tc.model))
			body := []byte(`{"model":"` + tc.model + `","prompt":"测试","custom":{"count":1234567890123456789}}`)
			_, _, err := ParseYYVideoRequest("application/json", body)
			require.Error(t, err)
			info, canonical, err := ParseYYCommonVideoRequest("application/json", body)
			require.NoError(t, err)
			require.Equal(t, tc.res, info.Resolution)
			require.Equal(t, tc.seconds, info.DurationSeconds)
			require.Equal(t, "1234567890123456789", gjson.GetBytes(canonical, "custom.count").Raw)
			for _, duration := range tc.durations {
				req, err := json.Marshal(map[string]any{"model": tc.model, "prompt": "ok", "duration_seconds": duration})
				require.NoError(t, err)
				_, _, err = ParseYYCommonVideoRequest("", req)
				require.NoError(t, err)
			}
		})
	}
	_, _, err := ParseYYCommonVideoRequest("", []byte(`{"model":"seedance-2.5","prompt":"official"}`))
	require.Error(t, err)
}

func TestYYCommonVideoMediaAndBounds(t *testing.T) {
	ref := "https://cdn.example/img"
	cases := []struct {
		name, model string
		fields      map[string]any
		op          string
		wantErr     bool
	}{
		{"ordinary Muse data image", "muse-video", map[string]any{"input_reference": "data:image/png;base64,aGVsbG8="}, "image_to_video", false},
		{"ordinary Muse HTTP", "muse-video", map[string]any{"image_urls": []string{"http://cdn.example/img"}}, "image_to_video", false},
		{"ordinary Muse workbench image", "muse-video", map[string]any{"image": map[string]string{"url": ref}}, "image_to_video", false},
		{"Magi workbench reference list", "magi-2", map[string]any{"video_references": []string{ref}}, "image_to_video", false},
		{"workbench first frame", "muse-video", map[string]any{"first_frame": ref}, "", true},
		{"ordinary Muse corrupt data image", "muse-video", map[string]any{"input_reference": "data:image/png;base64,::"}, "", true},
		{"ordinary Muse five images", "muse-video", map[string]any{"images": []string{ref, ref, ref, ref, ref}}, "", true},
		{"ordinary Muse video refs", "muse-video", map[string]any{"videos": []string{ref}}, "", true},
		{"ordinary Muse unsupported seconds", "muse-video", map[string]any{"duration_seconds": 6}, "", true},
		{"ordinary Muse ratio", "muse-video", map[string]any{"aspect_ratio": "5:2"}, "text_to_video", false},
		{"Muse long ratio", "muse-video-60s", map[string]any{"aspect_ratio": "1:1"}, "", true},
		{"Muse long HTTP", "muse-video-60s", map[string]any{"image_urls": []string{"http://cdn.example/input"}}, "", true},
		{"Muse long seconds", "muse-video-60s", map[string]any{"seconds": "25"}, "", true},
		{"Muse long ref video upper", "muse-video-60s", map[string]any{"videos": []string{ref}, "options": map[string]any{"referenceVideoDurations": []float64{120}}}, "video_to_video", false},
		{"Muse long ref video too long", "muse-video-60s", map[string]any{"videos": []string{ref}, "options": map[string]any{"referenceVideoDurations": []float64{120.01}}}, "", true},
		{"Muse long mixed", "muse-video-60s", map[string]any{"videos": []string{ref}, "audio_urls": []string{ref}, "image_urls": []string{ref, ref}}, "video_to_video", false},
		{"Magi mixed schemes", "magi-2", map[string]any{"videos": []string{ref}, "audios": []string{"http://cdn.example/a"}, "seconds": "12"}, "image_to_video", false},
		{"Magi only audio", "magi-2", map[string]any{"audios": []string{ref}}, "image_to_video", false},
		{"Magi video op", "magi-2", map[string]any{"operation": "video_to_video", "videos": []string{ref}}, "", true},
		{"Magi data URI", "magi-2", map[string]any{"input_reference": "data:image/png;base64,aGVsbG8="}, "", true},
		{"Magi private", "magi-2", map[string]any{"audios": []string{"http://127.0.0.1/a"}}, "", true},
		{"Magi 720p", "magi-2", map[string]any{"resolution": "720p"}, "", true},
		{"Magi unicode limit", "magi-2", map[string]any{"prompt": strings.Repeat("猫", 20001)}, "", true},
		{"Magi native role reference", "magi-2", map[string]any{"media_inputs": []map[string]string{{"kind": "audio", "role": "reference", "url": ref}}}, "image_to_video", false},
		{"Magi native role audio_reference", "magi-2", map[string]any{"media_inputs": []map[string]string{{"kind": "audio", "role": "audio_reference", "url": ref}}}, "image_to_video", false},
		{"Magi unsupported frame", "magi-2", map[string]any{"media_inputs": []map[string]string{{"kind": "image", "role": "first_frame", "url": ref}}}, "", true},
		{"native and conflicting alias", "magi-2", map[string]any{"media_inputs": []map[string]string{{"kind": "image", "role": "reference", "url": ref}}, "images": []string{ref}}, "", true},
		{"contradicting duration", "magi-2", map[string]any{"duration_seconds": 6, "seconds": "4"}, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"model": tc.model, "prompt": "hello"}
			for k, v := range tc.fields {
				fields[k] = v
			}
			body, err := json.Marshal(fields)
			require.NoError(t, err)
			_, canonical, err := ParseYYCommonVideoRequest("", body)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.op, gjson.GetBytes(canonical, "operation").String())
			require.False(t, gjson.GetBytes(canonical, "image_urls").Exists())
			require.False(t, gjson.GetBytes(canonical, "audios").Exists())
			if tc.name == "Magi mixed schemes" {
				require.Equal(t, "http://cdn.example/a", gjson.GetBytes(canonical, "media_inputs.1.url").String())
				require.Equal(t, "reference", gjson.GetBytes(canonical, "media_inputs.1.role").String())
			}
		})
	}
}

func TestYYCommonVideoSDKAndNativeExtensions(t *testing.T) {
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	for _, f := range [][2]string{{"model", "magi-2"}, {"prompt", "123"}, {"seconds", "8"}, {"media_inputs[0][kind]", "video"}, {"media_inputs[0][role]", "reference"}, {"media_inputs[0][url]", "http://cdn.example/movie"}, {"media_inputs[0][extra][flag]", "false"}, {"options[refWeight]", "0.1"}} {
		require.NoError(t, writer.WriteField(f[0], f[1]))
	}
	require.NoError(t, writer.Close())
	info, body, err := ParseYYCommonVideoRequest(writer.FormDataContentType(), buf.Bytes())
	require.NoError(t, err)
	require.Equal(t, []string{"http://cdn.example/movie"}, info.InputVideoURLs)
	require.Equal(t, "image_to_video", gjson.GetBytes(body, "operation").String())
	require.Equal(t, gjson.False, gjson.GetBytes(body, "media_inputs.0.extra.flag").Type)
	require.Equal(t, 0.1, gjson.GetBytes(body, "options.refWeight").Float())
}

func TestYYCommonVideoTransportAccount(t *testing.T) {
	ctx := context.Background()
	account := seedanceTestAccount()
	account.Credentials["base_url"] = "https://yy.example/test/v1"
	up := &grokMediaContentUpstreamStub{}
	s := &OpenAIGatewayService{httpUpstream: up}
	body := []byte(`{"model":"muse-video","prompt":"cat","version":"video.v1"}`)
	_, err := s.CreateYYVideo(ctx, account, "muse-video", body, "")
	require.Error(t, err)
	require.Empty(t, up.requests)
	account.Credentials["openai_capabilities"] = []string{string(OpenAIEndpointCapabilityYY2CommonVideo)}
	up.response = grokMediaContentStatusResponse(`{"id":"yy-job","status":"queued"}`)
	id, err := s.CreateYYVideo(ctx, account, "muse-video", body, "")
	require.NoError(t, err)
	require.Equal(t, "/test/v1/videos", up.request.URL.Path)
	require.Empty(t, up.request.Header.Get("Idempotency-Key"))
	account.Credentials["openai_capabilities"] = nil // Already accepted jobs use their original account.
	up.response = grokMediaContentStatusResponse(`{"id":"yy-job","status":"completed"}`)
	status, err := s.GetYYVideoStatus(ctx, account, "muse-video", id)
	require.NoError(t, err)
	require.Equal(t, "completed", status.State)
}
