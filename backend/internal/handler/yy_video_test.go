//go:build unit

package handler

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestYYVideoRoutesByGroupWithSharedModelName(t *testing.T) {
	const native = `{"version":"video.v1","model":"seedance-2.5","operation":"image_to_video","prompt":"waves","duration_seconds":8,"resolution":"1080p","aspect_ratio":"16:9","media_inputs":[{"kind":"image","role":"reference","url":"https://cdn.example.com/photo.png"}],"options":{"future":{"preserve":true}}}`
	const old = `{"model":"seedance-2.5","prompt":"waves","duration":8,"aspect_ratio":"16:9","images":["https://cdn.example.com/photo.png"]}`
	fixed, perSecond := 1.60, 0.72
	for _, tc := range []struct {
		name, provider, cap, body string
		mode                      service.BillingMode
		price                     *float64
		status                    int
	}{
		{"official group native video", service.GroupVideoProviderYY2Official, string(service.OpenAIEndpointCapabilityYY2OfficialVideo), native, service.BillingModeVideo, &perSecond, 200},
		{"default group Tidegate", "", string(service.OpenAIEndpointCapabilitySeedanceQueue), old, service.BillingModePerRequest, &fixed, 200},
		{"official group excludes old provider", service.GroupVideoProviderYY2Official, string(service.OpenAIEndpointCapabilitySeedanceQueue), native, service.BillingModeVideo, &perSecond, 503},
		{"default group excludes YY provider", "", string(service.OpenAIEndpointCapabilityYY2OfficialVideo), old, service.BillingModePerRequest, &fixed, 503},
		{"official group rejects fixed task price", service.GroupVideoProviderYY2Official, string(service.OpenAIEndpointCapabilityYY2OfficialVideo), native, service.BillingModePerRequest, &fixed, 503},
		{"official group blocks another Tidegate model", service.GroupVideoProviderYY2Official, string(service.OpenAIEndpointCapabilitySeedanceQueue), `{"model":"seedance-2.5-pro","prompt":"test"}`, service.BillingModePerRequest, &fixed, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, slots, _, _ := newGrokMediaSlotHandlerWithCapabilities(t, false, false, []string{tc.cap}, service.PlatformOpenAI)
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
			if tc.provider == "" {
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
