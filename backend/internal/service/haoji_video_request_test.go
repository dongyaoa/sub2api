//go:build unit

package service

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestHaojiVideoModels(t *testing.T) {
	for _, tc := range []struct {
		model, res, ratio, size string
		max                     int
	}{
		{"happywan", "480p", "16:9", "854x480", 45},
		{"happywan-seconds", "1080p", "21:9", "2520x1080", 45},
		{"seedance-2.5", "720p", "1:1", "720x720", 30},
		{"seedance-2.6", "4k", "adaptive", "adaptive-4k", 30},
		{"pixverse-v7", "2k", "3:4", "1440x1920", 60},
	} {
		t.Run(tc.model, func(t *testing.T) {
			req := fmt.Sprintf(`{"model":%q,"prompt":"雨后的山谷","duration":"%d","resolution":%q,"aspect_ratio":%q}`,
				tc.model, tc.max, tc.res, tc.ratio)
			payload, err := NormalizeHaojiVideoRequest("application/json; charset=utf-8", []byte(req))
			require.NoError(t, err)
			require.JSONEq(t, fmt.Sprintf(`{"model":%q,"prompt":"雨后的山谷","seconds":%d,"size":%q}`, tc.model, tc.max, tc.size), string(payload))
			seconds, size, res := haojiVideoDimensions(payload)
			require.Equal(t, fmt.Sprint(tc.max), seconds)
			require.Equal(t, tc.size, size)
			require.Equal(t, tc.res, res)
			again, err := NormalizeHaojiVideoRequest("", payload)
			require.NoError(t, err)
			require.Equal(t, payload, again)
			_, err = NormalizeHaojiVideoRequest("", bytes.Replace(payload, []byte(fmt.Sprintf(`"seconds":%d`, tc.max)), []byte(fmt.Sprintf(`"seconds":%d`, tc.max+1)), 1))
			require.Error(t, err)
		})
	}
}

func TestHaojiVideoNativeReferences(t *testing.T) {
	const input = `{
		"model":"seedance-2.6","prompt":"镜头拉远","seconds":"6","resolution":"4K","mode":"reference",
		"reference_image_urls":["https://cdn.example/a.png","data:image/gif;base64,R0lGODlh"],
		"reference_videos":[{"video_url":"http://cdn.example/b.mp4"}],
		"reference_audios":[{"audio_url":"data:audio/mpeg;base64,SUQz"}],
		"metadata":{"client_request_id":"订单-123"},"enable_audio":true
	}`
	body, err := NormalizeHaojiVideoRequest("", []byte(input))
	require.NoError(t, err)
	require.JSONEq(t, `{
		"model":"seedance-2.6","prompt":"镜头拉远","seconds":6,"size":"adaptive-4k","mode":"reference",
		"reference_images":[{"image_url":"https://cdn.example/a.png"},{"image_url":"data:image/gif;base64,R0lGODlh"}],
		"reference_videos":[{"video_url":"http://cdn.example/b.mp4"}],
		"reference_audios":[{"audio_url":"data:audio/mpeg;base64,SUQz"}],
		"metadata":{"client_request_id":"订单-123"},"enable_audio":true
	}`, string(body))
	body, err = NormalizeHaojiVideoRequest("", []byte(`{"model":"seedance-2.5","prompt":"wave","seconds":6,"resolution":"720p","mode":"reference","reference_audios":[{"audio_url":"https://cdn.example/c.wav"}]}`))
	require.NoError(t, err)
	require.Equal(t, "1280x720", gjson.GetBytes(body, "size").String())
	body, err = NormalizeHaojiVideoRequest("", []byte(`{"model":"happywan","prompt":"wave","duration":8,"size":"720x1280","input_reference":"https://cdn.example/a.png","last_frame":{"image_url":"https://cdn.example/b.png"}}`))
	require.NoError(t, err)
	require.Equal(t, "https://cdn.example/a.png", gjson.GetBytes(body, "first_frame.image_url").String())
	require.False(t, gjson.GetBytes(body, "input_reference").Exists())
}

func TestHaojiVideoModerationAndBillingInputs(t *testing.T) {
	body := []byte(`{"model":"happywan-seconds","prompt":"a river","seconds":"12","size":"854x480","reference_image_urls":["https://cdn.example/a.jpg"],"reference_videos":[{"video_url":"https://cdn.example/b.mp4"}]}`)
	info, normalized, err := ParseProviderVideoRequest(OpenAIEndpointCapabilityHaojiVideo, "happywan-seconds", "application/json", body)
	require.NoError(t, err)
	require.Equal(t, "happywan-seconds", info.Model)
	require.Equal(t, "a river", info.Prompt)
	require.Equal(t, "480p", info.Resolution)
	require.Equal(t, "16:9", info.AspectRatio)
	require.Equal(t, "854x480", info.Size)
	require.Equal(t, 12, info.DurationSeconds)
	require.Equal(t, []string{"https://cdn.example/a.jpg"}, info.InputImageURLs)
	require.Equal(t, []string{"https://cdn.example/b.mp4"}, info.InputVideoURLs)
	require.Equal(t, info.Model, gjson.GetBytes(normalized, "model").String())
	_, _, err = ParseProviderVideoRequest(OpenAIEndpointCapabilityHaojiVideo, "happywan", "application/json", body)
	require.Error(t, err)
}

func TestHaojiVideoRejectsInvalidFields(t *testing.T) {
	for _, extra := range []string{
		`"seconds":4`, `"size":"1280x720"`, `"seconds":4,"resolution":"720p"`, `"seconds":4,"size":"1024x576"`,
		`"seconds":4.5,"size":"1280x720"`, `"seconds":4,"duration":6,"size":"1280x720"`,
		`"seconds":3,"size":"1280x720"`, `"seconds":4,"size":"1280x720","aspect_ratio":"9:16"`,
		`"seconds":4,"size":"1280x720","resolution":"1080p"`,
	} {
		_, err := NormalizeHaojiVideoRequest("", []byte(`{"model":"seedance-2.5","prompt":"test",`+extra+`}`))
		require.Error(t, err, extra)
	}
	for _, extra := range []string{
		`"enable_audio":false`, `"enable_audio":"true"`, `"metadata":{"client_request_id":"a/b"}`,
		`"metadata":{"client_request_id":"order","other":true}`, `"metadata":{"client_request_id":"a\nb"}`,
		`"metadata":{"client_request_id":"` + strings.Repeat("字", 201) + `"}`, `"mode":"reference"`, `"mode":"extend"`,
		`"mode":"t2v","reference_image_urls":["https://cdn.example/a"]`,
		`"last_frame":{"image_url":"https://cdn.example/a"}`,
		`"input_reference":"https://cdn.example/a","image":"https://cdn.example/a"`,
		`"image":"https://cdn.example/a","reference_image_urls":["https://cdn.example/a"]`,
		`"reference_image_urls":[],"reference_images":[]`, `"reference_images":["https://cdn.example/a"]`,
		`"reference_images":[{"image_url":"https://cdn.example/a","unexpected":true}]`,
		`"reference_image_urls":["http://127.0.0.1/a"]`, `"reference_image_urls":["http://user:pass@example.com/a"]`,
		`"reference_image_urls":["data:image/png;base64,!!"]`, `"reference_image_urls":["data:image/webp;base64,R0lGODlh"]`,
		`"reference_videos":[{"video_url":"data:image/gif;base64,R0lGODlh"}]`,
		`"reference_audios":[{"audio_url":"https://cdn.example/b.wav"}]`,
		`"images":[]`, `"watermark":false`, `"seed":1`, `"media_inputs":[]`, `"n":1`, `"group":"test"`,
	} {
		_, err := NormalizeHaojiVideoRequest("", []byte(`{"model":"happywan","prompt":"test","seconds":4,"size":"1280x720",`+extra+`}`))
		require.Error(t, err, extra)
	}
	for _, req := range []string{
		`{"model":"pixverse-v7","prompt":"a","seconds":4,"size":"adaptive-720p"}`,
		`{"model":"pixverse-v7","prompt":"a","seconds":4,"size":"1280x720","input_reference":"https://cdn.example/a","last_frame":{"image_url":"https://cdn.example/b"}}`,
		`{"model":"seedance-2.6","prompt":"a","seconds":4,"size":"854x480"}`,
		`{"model":"seedance-2.5-pro","prompt":"a","seconds":4,"size":"1280x720"}`,
		`{"model":"seedance-2.5","prompt":"a","seconds":4,"size":"adaptive-4k"}`,
		`{"model":"happywan","model":"seedance-2.5","prompt":"a","seconds":4,"size":"1280x720"}`,
		`{"model":"seedance-2.5","prompt":"a","seconds":4,"seconds":10,"size":"1280x720"}`,
		`{"model":"seedance-2.5","prompt":"a","seconds":[4],"size":"1280x720"}`,
		`{"model":"seedance-2.5","prompt":"a","seconds":4,"size":"1280x720"}{}`,
	} {
		_, err := NormalizeHaojiVideoRequest("", []byte(req))
		require.Error(t, err, req)
	}
}

func TestHaojiVideoMediaLimits(t *testing.T) {
	for _, tc := range []struct {
		model, kind   string
		prompt, count int
		valid         bool
	}{
		{"happywan", "image", 5000, 50, true},
		{"happywan-seconds", "image", 5001, 46, false},
		{"happywan", "image", 15000, 45, true},
		{"happywan", "image", 15001, 1, false},
		{"seedance-2.5", "image", 10000, 31, false},
		{"seedance-2.6", "video", 10000, 10, true},
		{"seedance-2.6", "audio", 10001, 1, false},
		{"pixverse-v7", "video", 1, 6, false},
		{"pixverse-v7", "audio", 1, 5, true},
	} {
		list := make([]map[string]string, tc.count)
		for i := range list {
			list[i] = map[string]string{tc.kind + "_url": fmt.Sprintf("https://cdn.example/%d", i)}
		}
		raw, err := json.Marshal(map[string]any{"model": tc.model, "prompt": strings.Repeat("山", tc.prompt), "seconds": 4, "size": "1280x720", "reference_" + tc.kind + "s": list})
		require.NoError(t, err)
		_, err = NormalizeHaojiVideoRequest("", raw)
		require.Equal(t, tc.valid, err == nil, "%+v: %v", tc, err)
	}
}

func TestHaojiVideoMultipart(t *testing.T) {
	build := func(name string, data []byte, fields ...[2]string) ([]byte, error) {
		var buf bytes.Buffer
		writer := multipart.NewWriter(&buf)
		require.NoError(t, writer.WriteField("model", "seedance-2.5"))
		require.NoError(t, writer.WriteField("prompt", "test"))
		for _, field := range fields {
			require.NoError(t, writer.WriteField(field[0], field[1]))
		}
		if data != nil {
			part, err := writer.CreateFormFile(name, "input.bin")
			require.NoError(t, err)
			_, err = part.Write(data)
			require.NoError(t, err)
		}
		require.NoError(t, writer.Close())
		return NormalizeHaojiVideoRequest(writer.FormDataContentType(), buf.Bytes())
	}
	body, err := build("input_reference", []byte("GIF89a"))
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"seedance-2.5","prompt":"test","size":"720x1280","seconds":4,"first_frame":{"image_url":"data:image/gif;base64,R0lGODlh"}}`, string(body))
	body, err = build("images[]", []byte("GIF89a"), [2]string{"duration", "6"}, [2]string{"size", "1080p"}, [2]string{"ratio", "keep_ratio"}, [2]string{"generate_audio", "true"}, [2]string{"reference_images", "https://cdn.example/ref.jpg"})
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"seedance-2.5","prompt":"test","size":"adaptive-1080p","seconds":6,"enable_audio":true,"reference_images":[{"image_url":"https://cdn.example/ref.jpg"},{"image_url":"data:image/gif;base64,R0lGODlh"}]}`, string(body))
	body, err = build("", nil, [2]string{"image", "https://cdn.example/a"}, [2]string{"image", "https://cdn.example/b"})
	require.NoError(t, err)
	require.Equal(t, int64(2), gjson.GetBytes(body, "reference_images.#").Int())
	_, err = build("videos", []byte("GIF89a"))
	require.Error(t, err)
	_, err = build("first_frame", []byte("text"))
	require.Error(t, err)
	_, err = build("", nil, [2]string{"model", "happywan"})
	require.Error(t, err)
}
