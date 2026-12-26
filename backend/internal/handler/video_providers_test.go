//go:build unit

package handler

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestVideoProviderCreationAndReplay(t *testing.T) {
	for _, tc := range []struct {
		model, host, body, field string
		mode                     service.BillingMode
	}{
		{"seedance-2.5", "https://haoji.io", `{"model":"seedance-2.5","prompt":"waves","resolution":"720p","aspect_ratio":"16:9","seconds":30,"metadata":{"client_request_id":"test-order"}}`, "size", service.BillingModeVideo},
		{"happywan", "https://api.haoji.io/v1", `{"model":"happywan","prompt":"waves","size":"1920x1080","seconds":45}`, "size", service.BillingModePerRequest},
		{"seedance-2.0-fast", "https://haoji.io", `{"model":"seedance-2.0-fast","prompt":"waves","size":"adaptive-480p","seconds":4}`, "size", service.BillingModePerRequest},
		{"seedance-2.6-flash", "https://haoji.io", `{"model":"seedance-2.6-flash","prompt":"waves","size":"1280x720","seconds":30,"reference_audios":[{"audio_url":"https://cdn.example/a.wav"}]}`, "reference_audios", service.BillingModePerRequest},
		{"muse2", "https://haoji.io", `{"model":"muse2","size":"1280x720","last_frame":{"image_url":"https://cdn.example/end.jpg"}}`, "last_frame.image_url", service.BillingModeVideo},
		{"minimax-h3", "https://across.fyi", `{"model":"minimax-h3","prompt":"waves","resolution":"1088p","seconds":3,"reference_images":["https://cdn.example.org/boat.jpg"]}`, "reference_images", service.BillingModeVideo},
		{"happywanJM", "https://across.fyi", `{"model":"happywanJM","prompt":"waves","resolution":"480p","seconds":15}`, "aspect_ratio", service.BillingModeVideo},
	} {
		t.Run(tc.model, func(t *testing.T) {
			h, slots, _, upstream := newGrokMediaSlotHandlerWithOrigin(t, false, false, tc.host, nil, service.PlatformOpenAI)
			store := &seedanceHandlerTaskStore{}
			h.seedanceQueue = store
			price := 0.05
			send := func(body string) string {
				c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", body)
				key.Group.ModelPricing = []service.ChannelModelPricing{{Models: []string{tc.model}, BillingMode: tc.mode, PerRequestPrice: &price}}
				if tc.model != "seedance-2.5" {
					c.Request.Header.Set("Idempotency-Key", "test-order")
				}
				h.GrokVideoGeneration(c)
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				return gjson.GetBytes(w.Body.Bytes(), "id").String()
			}
			id := send(tc.body)
			require.NotEmpty(t, id)
			require.Equal(t, tc.model, store.task.UpstreamModel)
			require.True(t, gjson.GetBytes(store.task.Payload, tc.field).Exists())
			require.False(t, gjson.GetBytes(store.task.Payload, "duration_seconds").Exists())
			require.Equal(t, "test-order", store.idempotencyKey)
			require.Equal(t, id, send(tc.body))
			require.Equal(t, 1, store.submits)
			require.Zero(t, upstream.calls)
			store.task.State = "completed"
			get, media, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id+"/content", "")
			h.GrokVideoContent(get)
			require.Equal(t, 200, media.Code)
			require.Equal(t, "mp4", media.Body.String())
			poll, out, other := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id, "")
			other.ID++
			h.GrokVideoStatus(poll)
			require.Equal(t, 404, out.Code)
			slots.assertReleased(t)
		})
	}
}

func TestVideoPreviewRequiresOwnedTask(t *testing.T) {
	h, _, _, _ := newGrokMediaSlotHandlerWithOrigin(t, false, false, "https://across.fyi", nil, service.PlatformOpenAI)
	store := &seedanceHandlerTaskStore{}
	h.seedanceQueue = store
	c, w, _ := seedanceVideoContext(http.MethodPost, "/v1/videos", `{"model":"kling-4.5","draft_task_id":"external-id","resolution":"1080p"}`)
	h.GrokVideoGeneration(c)
	require.Equal(t, 404, w.Code, w.Body.String())
	require.Zero(t, store.submits)
}
