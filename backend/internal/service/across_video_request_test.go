//go:build unit

package service

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAcrossVideoRequestLimits(t *testing.T) {
	for _, tc := range []struct {
		model                               string
		minDuration, maxDuration, maxPrompt int
		tiers                               []string
	}{
		{"kling-4.5", 3, 45, 16000, []string{"480p", "1080p"}},
		{"happywanJM", 4, 45, 5000, []string{"480p", "720p", "1080p"}},
		{"minimax-h3", 3, 15, 5000, []string{"480p", "768p", "1088p", "1440p", "1536p"}},
		{"minimax-h3-30s", 3, 30, 5000, []string{"480p", "768p", "1088p", "1440p", "1536p"}},
		{"muse-video-2", 5, 30, 4000, []string{"720p"}},
	} {
		t.Run(tc.model, func(t *testing.T) {
			fields := map[string]any{"model": tc.model, "prompt": strings.Repeat("云", tc.maxPrompt)}
			for _, res := range tc.tiers {
				fields["resolution"] = res
				for _, seconds := range []int{tc.minDuration - 1, tc.minDuration, tc.maxDuration, tc.maxDuration + 1} {
					fields["seconds"] = seconds
					body, err := json.Marshal(fields)
					require.NoError(t, err)
					got, err := NormalizeAcrossVideoRequest("application/json; charset=utf-8", body)
					if seconds < tc.minDuration || seconds > tc.maxDuration {
						require.Error(t, err)
						continue
					}
					require.NoError(t, err)
					obj := gjson.ParseBytes(got)
					require.Equal(t, tc.model, obj.Get("model").String())
					require.Equal(t, res, obj.Get("resolution").String())
					require.Equal(t, int64(seconds), obj.Get("seconds").Int())
					require.Equal(t, "16:9", obj.Get("aspect_ratio").String())
					require.False(t, obj.Get("version").Exists())
				}
			}
			fields["seconds"] = 5
			fields["prompt"] = strings.Repeat("云", tc.maxPrompt+1)
			body, err := json.Marshal(fields)
			require.NoError(t, err)
			_, err = NormalizeAcrossVideoRequest("", body)
			require.Error(t, err)
		})
	}
}

func TestAcrossVideoNativePayloads(t *testing.T) {
	for _, tc := range []struct{ name, input, output string }{
		{"Kling defaults", `{"model":"kling-4.5","prompt":"a"}`, `{"model":"kling-4.5","prompt":"a","resolution":"480p","seconds":5,"aspect_ratio":"16:9"}`},
		{"MiniMax sound", `{"model":"minimax-h3","prompt":"a","duration_seconds":10,"reference_images":["data:image/jpeg;base64,YWJj"]}`, `{"model":"minimax-h3","prompt":"a","seconds":10,"resolution":"768p","aspect_ratio":"16:9","with_sound":true,"reference_images":["data:image/jpeg;base64,YWJj"]}`},
		{"MiniMax long", `{"model":"minimax-h3-30s","prompt":"a","seconds":"30","resolution":"1088P","with_sound":false,"reference_audios":["https://media.example.com/a.wav"]}`, `{"model":"minimax-h3-30s","prompt":"a","seconds":30,"resolution":"1088p","aspect_ratio":"16:9","with_sound":false,"reference_audios":["https://media.example.com/a.wav"]}`},
		{"HappyWan exact case and order", `{"model":"happywanJM","prompt":"a","seconds":20,"reference_images":["https://media.example.com/b","https://media.example.com/a"],"reference_videos":["https://media.example.com/v.mp4"]}`, `{"model":"happywanJM","prompt":"a","seconds":20,"resolution":"720p","aspect_ratio":"16:9","reference_images":["https://media.example.com/b","https://media.example.com/a"],"reference_videos":["https://media.example.com/v.mp4"]}`},
		{"Muse mixed references", `{"model":"muse-video-2","prompt":"a","aspect_ratio":"9:16","reference_images":["https://media.example.com/a"],"reference_videos":["https://media.example.com/v.mp4"],"reference_audios":["https://media.example.com/t.mp3"]}`, `{"model":"muse-video-2","prompt":"a","seconds":5,"resolution":"720p","aspect_ratio":"9:16","reference_images":["https://media.example.com/a"],"reference_videos":["https://media.example.com/v.mp4"],"reference_audios":["https://media.example.com/t.mp3"]}`},
		{"upgrade preserves omitted duration", `{"model":"kling-4.5","draft_task_id":"video_123","resolution":"1080p"}`, `{"model":"kling-4.5","draft_task_id":"video_123","resolution":"1080p"}`},
		{"upgrade explicit duration", `{"model":"kling-4.5","draft_task_id":"video_123","resolution":"1080p","seconds":"10"}`, `{"model":"kling-4.5","draft_task_id":"video_123","resolution":"1080p","seconds":10}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeAcrossVideoRequest("", []byte(tc.input))
			require.NoError(t, err)
			require.JSONEq(t, tc.output, string(got))
		})
	}
	seconds, size, res := acrossVideoDimensions([]byte(`{"seconds":30,"resolution":"1440p","aspect_ratio":"9:16"}`))
	require.Equal(t, "30", seconds)
	require.Equal(t, "1440x2560", size)
	require.Equal(t, "1440p", res)
}

func TestAcrossVideoKlingFrameForm(t *testing.T) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for k, v := range map[string]string{"model": "kling-4.5", "prompt": "a", "seconds": "7", "image_url": "https://media.example.com/first.png", "last_frame_url": "https://media.example.com/end.jpg"} {
		require.NoError(t, form.WriteField(k, v))
	}
	require.NoError(t, form.Close())
	got, err := NormalizeAcrossVideoRequest(form.FormDataContentType(), buf.Bytes())
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"kling-4.5","prompt":"a","seconds":7,"resolution":"480p","aspect_ratio":"auto","image_url":"https://media.example.com/first.png","last_frame_url":"https://media.example.com/end.jpg"}`, string(got))
}

func TestAcrossVideoInvalidRequests(t *testing.T) {
	for _, body := range []string{
		`{"model":"kling-4.5-once","prompt":"a"}`,
		`{"model":"kling-4.5","model":"minimax-h3","prompt":"a"}`,
		`{"model":"happywanjm","prompt":"a"}`,
		`{"model":"happywan","prompt":"a"}`,
		`{"model":"kling-4.5","prompt":"a","resolution":"720p"}`,
		`{"model":"kling-4.5","prompt":"a","reference_images":[]}`,
		`{"model":"kling-4.5","prompt":"a","last_frame_url":"https://media.example.com/end.jpg"}`,
		`{"model":"kling-4.5","prompt":"a","image_url":"https://media.example.com/a.WEBP?q=test"}`,
		`{"model":"kling-4.5","prompt":"a","image_url":"https://127.0.0.1/a.png"}`,
		`{"model":"kling-4.5","prompt":"a","image_url":"https://u:p@media.example.com/a.png"}`,
		`{"model":"kling-4.5","draft_task_id":"video_123","resolution":"480p"}`,
		`{"model":"kling-4.5","draft_task_id":"video_123","resolution":"1080p","prompt":"a"}`,
		`{"model":"kling-4.5","draft_task_id":"../video_123","resolution":"1080p"}`,
		`{"model":"happywanJM","draft_task_id":"video_123","resolution":"1080p"}`,
		`{"model":"happywanJM","prompt":"a","seconds":4,"duration":5}`,
		`{"model":"happywanJM","prompt":"a","reference_images":[{"image_url":"https://example.com/a"}]}`,
		`{"model":"minimax-h3","prompt":"a","with_sound":"false"}`,
		`{"model":"minimax-h3","prompt":"a","resolution":"2k"}`,
		`{"model":"minimax-h3","prompt":"a","media_inputs":[]}`,
		`{"model":"minimax-h3","prompt":"a","seconds":4.5}`,
		`{"model":"minimax-h3","prompt":"a","reference_images":["data:audio/wav;base64,YWJj"]}`,
		`{"model":"minimax-h3-30s","prompt":"a","reference_videos":["https://example.com/a"]}`,
		`{"model":"muse-video-2","prompt":"a","reference_videos":["http://example.com/a"]}`,
		`{"model":"muse-video-2","prompt":"a","reference_images":["data:image/jpeg;base64,YWJj"]}`,
		`{"model":"muse-video-2","prompt":"a","aspect_ratio":"auto"}`,
		`{"model":"muse-video-2","prompt":"a","reference_audios":null}`,
	} {
		_, err := NormalizeAcrossVideoRequest("", []byte(body))
		require.Error(t, err, body)
	}
}

func TestAcrossVideoReferenceLimits(t *testing.T) {
	for _, tc := range []struct {
		model                  string
		images, videos, audios int
		valid                  bool
	}{
		{"happywanJM", 50, 0, 0, true},
		{"happywanJM", 30, 10, 10, true},
		{"happywanJM", 31, 10, 10, false},
		{"happywanJM", 0, 11, 0, false},
		{"minimax-h3", 9, 0, 3, true},
		{"minimax-h3-30s", 10, 0, 0, false},
		{"minimax-h3-30s", 9, 0, 4, false},
		{"muse-video-2", 8, 1, 1, true},
		{"muse-video-2", 8, 1, 2, false},
		{"muse-video-2", 0, 6, 0, false},
	} {
		fields := map[string]any{"model": tc.model, "prompt": "a"}
		for k, n := range map[string]int{"reference_images": tc.images, "reference_videos": tc.videos, "reference_audios": tc.audios} {
			if n > 0 {
				fields[k] = strings.Fields(strings.Repeat("https://example.com/media ", n))
			}
		}
		body, err := json.Marshal(fields)
		require.NoError(t, err)
		_, err = NormalizeAcrossVideoRequest("", body)
		if tc.valid {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
}
