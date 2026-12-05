//go:build unit

package handler

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Canvas's standard Videos template sends multipart form fields, then polls
// the returned id and fetches the completed task's content as a Blob.
func TestCanvasVideosTemplateMiniMax(t *testing.T) {
	for _, tc := range []struct {
		name, seconds, size, tier string
		status                    int
	}{
		{"automatic size", "4", "", "768p", http.StatusOK},
		{"manual 2K", "4", "2560x1440", "2k", http.StatusOK},
		{"Canvas default size is unsupported for H3", "6", "1280x720", "", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandlerWithOrigin(t, false, false, "https://api.yy2img.ai", nil, service.PlatformOpenAI)
			store := &seedanceHandlerTaskStore{}
			h.seedanceQueue = store
			var form bytes.Buffer
			writer := multipart.NewWriter(&form)
			require.NoError(t, writer.WriteField("model", "minimax-h3"))
			require.NoError(t, writer.WriteField("prompt", "a landscape"))
			require.NoError(t, writer.WriteField("seconds", tc.seconds))
			if tc.size != "" {
				require.NoError(t, writer.WriteField("size", tc.size))
			}
			require.NoError(t, writer.Close())
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", form.String())
			c.Request.Header.Set("Content-Type", writer.FormDataContentType())
			price := 0.06
			key.Group.ModelPricing = []service.ChannelModelPricing{{Models: []string{"minimax-h3"}, BillingMode: service.BillingModeVideo, PerRequestPrice: &price}}
			h.GrokVideoGeneration(c)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			slots.assertReleased(t)
			require.Zero(t, upstream.calls)
			if tc.status != http.StatusOK {
				require.Zero(t, store.submits)
				return
			}
			require.Equal(t, "text_to_video", gjson.GetBytes(store.task.Payload, "operation").String())
			require.Equal(t, tc.tier, gjson.GetBytes(store.task.Payload, "resolution").String())
			require.Equal(t, tc.seconds, gjson.GetBytes(store.task.Payload, "duration_seconds").String())
			id := gjson.GetBytes(w.Body.Bytes(), "id").String()
			for _, state := range []string{"queued", "in_progress", "completed"} {
				store.task.State = state
				poll, out, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id, "")
				h.GrokVideoStatus(poll)
				require.Equal(t, http.StatusOK, out.Code)
				require.Equal(t, state, gjson.GetBytes(out.Body.Bytes(), "status").String())
			}
			get, media, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id+"/content", "")
			h.GrokVideoContent(get)
			require.Equal(t, http.StatusOK, media.Code)
			require.Equal(t, "video/mp4", media.Header().Get("Content-Type"))
			require.Equal(t, "mp4", media.Body.String())
		})
	}
}

func TestYYVideoRoutesByAccountWithSharedModelName(t *testing.T) {
	const native = `{"version":"video.v1","model":"seedance-2.5","operation":"image_to_video","prompt":"waves","duration_seconds":8,"resolution":"1080p","aspect_ratio":"16:9","media_inputs":[{"kind":"image","role":"reference","url":"https://cdn.example.com/photo.png"}],"options":{"future":{"preserve":true}}}`
	const old = `{"model":"seedance-2.5","prompt":"waves","duration":8,"aspect_ratio":"16:9","images":["https://cdn.example.com/photo.png"]}`
	fixed, perSecond := 1.60, 0.72
	for _, tc := range []struct {
		name, provider, origin, body string
		mode                         service.BillingMode
		price                        *float64
		status                       int
	}{
		{"ordinary group with video.v1 account", "", "https://api.yy2img.ai/v1", native, service.BillingModeVideo, &perSecond, 200},
		{"ordinary group with queue account", "", "https://ai-proxy.niaotv.art/v1", old, service.BillingModePerRequest, &fixed, 200},
		{"queue account rejects incompatible dimensions", service.GroupVideoProviderYY2Official, "https://ai-proxy.niaotv.art/v1", native, service.BillingModeVideo, &perSecond, 400},
		{"video.v1 account rejects incompatible price", "", "https://api.yy2img.ai/v1", native, service.BillingModePerRequest, &fixed, 503},
		{"video.v1 account cannot provide queue Pro model", "", "https://api.yy2img.ai/v1", `{"model":"seedance-2.5-pro","prompt":"test"}`, service.BillingModePerRequest, &fixed, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, slots, _, _ := newGrokMediaSlotHandlerWithOrigin(t, false, false, tc.origin, nil, service.PlatformOpenAI)
			store := &seedanceHandlerTaskStore{}
			h.seedanceQueue = store
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", tc.body)
			key.Group.VideoProvider = tc.provider
			key.Group.ModelPricing = []service.ChannelModelPricing{{Models: []string{"seedance-2.5"}, BillingMode: tc.mode, PerRequestPrice: tc.price}}
			c.Request.Header.Set("Idempotency-Key", "one-generation")
			h.GrokVideoGeneration(c)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			slots.assertReleased(t)
			if tc.status != 200 {
				require.Zero(t, store.submits)
				return
			}
			if tc.origin == "https://ai-proxy.niaotv.art/v1" {
				require.Contains(t, store.task.ID, service.SeedanceQueueTaskPrefix)
				require.False(t, gjson.GetBytes(store.task.Payload, "media_inputs").Exists())
				return
			}
			require.Contains(t, store.task.ID, service.YYVideoTaskPrefix)
			require.Equal(t, "8", gjson.Get(w.Body.String(), "seconds").String())
			require.True(t, gjson.GetBytes(store.task.Payload, "options.future.preserve").Bool())
			require.Equal(t, "reference", gjson.GetBytes(store.task.Payload, "media_inputs.0.role").String())
			lookup, result, lookupKey := seedanceVideoContext(http.MethodGet, "/v1/videos/"+store.task.ID, "")
			lookupKey.Group.VideoProvider = tc.provider
			h.GrokVideoStatus(lookup)
			require.Equal(t, 200, result.Code)
			require.Equal(t, store.task.ID, gjson.Get(result.Body.String(), "id").String())
		})
	}
}
