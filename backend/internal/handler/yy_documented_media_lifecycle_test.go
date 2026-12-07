//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// Test store for the public HTTP lifecycle. Queue advances before completion
// use real workers; settlement already has independent per-provider coverage.
type yyPublicLifecycleStore struct {
	service.SeedanceQueueTaskStore
	due      chan *service.SeedanceQueueTask
	done     chan *service.SeedanceQueueTask
	terminal *service.SeedanceQueueTask
}

func (s *yyPublicLifecycleStore) Create(_ context.Context, task *service.SeedanceQueueTask) (*service.SeedanceQueueTask, error) {
	task.State, task.BillingState, task.CreatedAt = "queued", "pending", time.Now().UTC()
	copy := *task
	s.due <- &copy
	return task, nil
}

func (s *yyPublicLifecycleStore) ClaimDue(ctx context.Context, token string, _, _ time.Duration) (*service.SeedanceQueueTask, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case t := <-s.due:
		t.LeaseToken = token
		return t, nil
	}
}

func (s *yyPublicLifecycleStore) MarkSubmitting(context.Context, *service.SeedanceQueueTask) error {
	return nil
}

func (s *yyPublicLifecycleStore) SaveClaim(_ context.Context, t *service.SeedanceQueueTask, _ time.Duration) error {
	if t.State == "completed" || t.State == "failed" {
		s.terminal = t
		s.done <- t
	} else {
		s.due <- t
	}
	return nil
}

func (s *yyPublicLifecycleStore) GetOwned(_ context.Context, userID, keyID, groupID int64, id string) (*service.SeedanceQueueTask, error) {
	t := s.terminal
	if t == nil || t.ID != id || t.UserID != userID || t.APIKeyID != keyID || t.GroupID != groupID {
		return nil, service.ErrSeedanceQueueTaskNotFound
	}
	return t, nil
}

func TestYYDocumentedMediaPublicLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, model, res, ratio, operation, kind, role string
		seconds                                        int
		mode                                           service.BillingMode
		tier                                           string
	}{
		{"magi_2_text", "magi-2", "1080p", "16:9", "text_to_video", "", "", 4, service.BillingModePerRequest, "standard"},
		{"muse_text", "muse-video", "720p", "16:9", "text_to_video", "", "", 5, service.BillingModePerRequest, "5s"},
		{"flash_image", "seedance-2.5-flash", "720p", "16:9", "image_to_video", "image", "reference", 4, service.BillingModeVideo, "720p"},
		{"flash_video", "seedance-2.5-flash", "720p", "16:9", "video_to_video", "video", "reference", 4, service.BillingModeVideo, "720p"},
		{"flash_audio_only", "seedance-2.5-flash", "720p", "16:9", "", "audio", "audio_reference", 4, service.BillingModeVideo, "720p"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, _, up := newGrokMediaSlotHandlerWithOrigin(t, false, false, "https://api.yy2img.ai", nil, service.PlatformOpenAI)
			store := &yyPublicLifecycleStore{due: make(chan *service.SeedanceQueueTask, 1), done: make(chan *service.SeedanceQueueTask, 1)}
			worker := service.NewSeedanceQueueTasks(store, h.gatewayService, nil, nil)
			h.seedanceQueue = worker
			const prompt = "海边日落，镜头平稳向前。"
			body := map[string]any{"model": tc.model, "version": "video.v1", "prompt": prompt, "duration_seconds": tc.seconds, "resolution": tc.res, "aspect_ratio": tc.ratio}
			if tc.operation != "" {
				body["operation"] = tc.operation
			}
			if tc.kind != "" {
				body["media_inputs"] = []map[string]string{{"kind": tc.kind, "role": tc.role, "url": "https://assets.example/ref"}}
			}
			b, err := json.Marshal(body)
			require.NoError(t, err)
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", string(b))
			rate := 0.25
			key.Group.ModelPricing = []service.ChannelModelPricing{{Models: []string{tc.model}, BillingMode: tc.mode, Intervals: []service.PricingInterval{{TierLabel: tc.tier, PerRequestPrice: &rate}}}}
			h.GrokVideoGeneration(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			id := gjson.Get(w.Body.String(), "id").String()
			require.True(t, strings.HasPrefix(id, service.YYVideoTaskPrefix))
			require.Equal(t, "queued", gjson.Get(w.Body.String(), "status").String())

			var submitted []byte
			var requests []string
			var accountIDs []int64
			var auth []string
			up.call = func(r *http.Request, accountID int64) (*http.Response, error) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				accountIDs = append(accountIDs, accountID)
				auth = append(auth, r.Header.Get("Authorization"))
				contentType, data := "application/json", `{"id":"upstream-1","status":"queued"}`
				if r.Method == http.MethodPost {
					submitted, err = io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
				} else if strings.HasSuffix(r.URL.Path, "/content") {
					contentType, data = "video/mp4", "mock-mp4"
				} else {
					data = `{"id":"upstream-1","status":"completed","output_seconds":4,"progress":100}`
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(data))}, nil
			}
			worker.Start()
			defer worker.Stop()
			select {
			case finished := <-store.done:
				require.Equal(t, "completed", finished.State, finished.Error)
				require.Equal(t, tc.tier, finished.PricingTier)
			case <-time.After(3 * time.Second):
				t.Fatal("video worker did not observe completion")
			}
			require.JSONEq(t, string(b), string(submitted), "public create request changed during dispatch")
			status, sw, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id, "")
			h.GrokVideoStatus(status)
			require.Equal(t, http.StatusOK, sw.Code, sw.Body.String())
			require.Equal(t, "completed", gjson.Get(sw.Body.String(), "status").String())
			content, cw, _ := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id+"/content", "")
			h.GrokVideoContent(content)
			require.Equal(t, http.StatusOK, cw.Code, cw.Body.String())
			require.Equal(t, "mock-mp4", cw.Body.String())
			require.Equal(t, []string{"POST /v1/videos", "GET /v1/videos/upstream-1", "GET /v1/videos/upstream-1/content"}, requests)
			require.Equal(t, []int64{accountIDs[0], accountIDs[0], accountIDs[0]}, accountIDs)
			require.Equal(t, []string{"Bearer test-key", "Bearer test-key", "Bearer test-key"}, auth)
		})
	}
}
