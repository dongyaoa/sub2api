//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestMuseVideoUsesAccountOriginBeforeModelName(t *testing.T) {
	const commonBody = `{"model":"muse-video","prompt":"waves","version":"video.v1","operation":"image_to_video","media_inputs":[{"kind":"image","role":"reference","url":"https://a.example/p.jpg"},{"kind":"image","role":"reference","url":"https://a.example/q.jpg"}],"options":{"future":true}}`
	const nativeBody = `{"model":"muse-video","prompt":"waves","image":"https://a.example/p.jpg"}`
	const nativeOrigin = "https://media.example/v1"
	const commonOrigin = "https://api.yy2img.ai/v1"
	for _, tc := range []struct {
		name, groupProvider, origin, body string
		wantStatus                        int
	}{
		{"original Muse", "", nativeOrigin, nativeBody, 200},
		{"automatic common Muse", "", commonOrigin, commonBody, 200},
		{"saved group option does not override native account", service.GroupVideoProviderYY2Official, nativeOrigin, nativeBody, 200},
		{"saved group option does not override common account", service.GroupVideoProviderYY2Official, commonOrigin, commonBody, 200},
		{"unrelated video host cannot accept Muse", "", "https://ai-proxy.niaotv.art/v1", nativeBody, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, slots, _, up := newGrokMediaSlotHandlerWithOrigin(t, false, false, tc.origin, nil, service.PlatformOpenAI)
			store := &seedanceHandlerTaskStore{}
			h.seedanceQueue = store
			var legacyBody []byte
			const oldID = "original-muse-task"
			up.call = func(req *http.Request, _ int64) (*http.Response, error) {
				var err error
				legacyBody, err = io.ReadAll(req.Body)
				require.NoError(t, err)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"id":"original-muse-task","status":"queued"}`))}, nil
			}
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", tc.body)
			key.Group.VideoProvider = tc.groupProvider
			price := 0.4
			card := service.ChannelModelPricing{Models: []string{"muse-video"}, BillingMode: service.BillingModePerRequest, PerRequestPrice: &price}
			if tc.origin == commonOrigin {
				card.PerRequestPrice = nil
				card.Intervals = []service.PricingInterval{{TierLabel: "10s", PerRequestPrice: &price}}
			}
			key.Group.ModelPricing = []service.ChannelModelPricing{card}
			h.GrokVideoGeneration(c)
			require.Equal(t, tc.wantStatus, w.Code, w.Body.String())
			slots.assertReleased(t)
			if tc.wantStatus != 200 {
				require.Zero(t, up.calls)
				require.Zero(t, store.submits)
				if tc.wantStatus == http.StatusServiceUnavailable {
					require.Equal(t, "video_no_eligible_account", gjson.GetBytes(w.Body.Bytes(), "error.code").String())
					require.Equal(t, gjson.False, gjson.GetBytes(w.Body.Bytes(), "error.submitted").Type)
					require.NotContains(t, w.Body.String(), "YY2IMG")
				}
				return
			}
			if tc.origin == nativeOrigin {
				require.Zero(t, store.submits)
				require.Equal(t, 1, up.calls)
				require.Equal(t, oldID, gjson.Get(w.Body.String(), "id").String())
				require.Equal(t, "pending", gjson.Get(w.Body.String(), "status").String())
				require.Equal(t, int64(5), gjson.GetBytes(legacyBody, "duration").Int())
				require.Equal(t, "https://a.example/p.jpg", gjson.GetBytes(legacyBody, "image").String())
				require.False(t, gjson.GetBytes(legacyBody, "media_inputs").Exists())
				return
			}
			require.Zero(t, up.calls)
			require.Equal(t, 1, store.submits)
			require.True(t, strings.HasPrefix(store.task.ID, service.YYVideoTaskPrefix))
			require.Equal(t, int64(10), gjson.GetBytes(store.task.Payload, "duration_seconds").Int())
			require.Equal(t, int64(2), gjson.GetBytes(store.task.Payload, "media_inputs.#").Int())
			require.True(t, gjson.GetBytes(store.task.Payload, "options.future").Bool())
			// Completion and MP4 retrieval remain tied to the YY task even if
			// the administrator changes the group route after submission.
			store.task.State = "completed"
			get, wr, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+store.task.ID+"/content", "")
			h.GrokVideoContent(get)
			require.Equal(t, 200, wr.Code)
			require.Equal(t, "mp4", wr.Body.String())
			require.Equal(t, 0, up.calls)
		})
	}
}

func TestYYCommonVideoHandlerSelectsRequestedPriceTier(t *testing.T) {
	const magi = `{"model":"magi-2","prompt":"reference","duration_seconds":5,"media_inputs":[{"kind":"audio","role":"reference","url":"http://media.example.org/source.mp3"}]}`
	for _, tc := range []struct {
		model, payload, configuredTier string
		want                           int
	}{
		{"muse-video-60s", `{"model":"muse-video-60s","prompt":"waves","duration_seconds":60}`, "60s", 200},
		{"muse-video-60s", `{"model":"muse-video-60s","prompt":"waves","duration_seconds":60}`, "5s", 503},
		{"magi-2", magi, "premium", 200},
		{"magi-2", magi, "standard", 503},
		{"magi-2", `{"model":"magi-2","prompt":"waves","duration_seconds":5}`, "standard", 200},
	} {
		t.Run(tc.model+"/"+tc.configuredTier, func(t *testing.T) {
			h, slots, _, up := newGrokMediaSlotHandlerWithCapabilities(t, false, false, []string{string(service.OpenAIEndpointCapabilityYY2CommonVideo)}, service.PlatformOpenAI)
			store := &seedanceHandlerTaskStore{}
			h.seedanceQueue = store
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", tc.payload)
			key.Group.VideoProvider = service.GroupVideoProviderYY2Common
			price := 0.80
			key.Group.ModelPricing = []service.ChannelModelPricing{{Models: []string{tc.model}, BillingMode: service.BillingModePerRequest, Intervals: []service.PricingInterval{{TierLabel: tc.configuredTier, PerRequestPrice: &price}}}}
			h.GrokVideoGeneration(c)
			require.Equal(t, tc.want, w.Code, w.Body.String())
			slots.assertReleased(t)
			require.Zero(t, up.calls)
			if tc.want == 200 {
				require.Equal(t, 1, store.submits)
				require.Equal(t, tc.model, store.task.UpstreamModel)
				require.True(t, strings.HasPrefix(store.task.ID, service.YYVideoTaskPrefix))
			} else {
				require.Zero(t, store.submits)
			}
		})
	}
}
