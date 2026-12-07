//go:build unit

package handler

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type seedanceHandlerTaskStore struct {
	task           *service.SeedanceQueueTask
	idempotencyKey string
	submits        int
}

func (s *seedanceHandlerTaskStore) ReplayEndpoint(_ context.Context, key *service.APIKey, idem string) (service.OpenAIEndpointCapability, error) {
	if s.task == nil || s.idempotencyKey != idem || s.task.APIKeyID != key.ID {
		return "", nil
	}
	if strings.HasPrefix(s.task.ID, service.YYVideoTaskPrefix) {
		if service.IsYYCommonVideoModel(s.task.Model) {
			return service.OpenAIEndpointCapabilityYY2CommonVideo, nil
		}
		return service.OpenAIEndpointCapabilityYY2OfficialVideo, nil
	}
	return service.OpenAIEndpointCapabilitySeedanceQueue, nil
}

func (s *seedanceHandlerTaskStore) Replay(_ context.Context, key *service.APIKey, model string, payload []byte, idem string) (*service.SeedanceQueueTask, error) {
	if s.task == nil || key.ID != s.task.APIKeyID || idem != s.idempotencyKey {
		return nil, nil
	}
	if model != s.task.Model || !bytes.Equal(payload, s.task.Payload) {
		return nil, service.ErrSeedanceQueueIdempotencyConflict
	}
	return s.task, nil
}

func (s *seedanceHandlerTaskStore) Submit(_ context.Context, key *service.APIKey, account *service.Account, _ *service.UserSubscription, model, billingModel, upstreamModel string, payload []byte, idem string) (*service.SeedanceQueueTask, error) {
	s.submits++
	s.idempotencyKey = idem
	s.task = &service.SeedanceQueueTask{
		ID: service.SeedanceQueueTaskPrefix + "test", APIKeyID: key.ID, UserID: key.UserID,
		GroupID: *key.GroupID, AccountID: account.ID, Model: model, BillingModel: billingModel,
		UpstreamModel: upstreamModel, Payload: payload, CreatedAt: time.Unix(1700000000, 0),
		State: "queued", Seconds: gjson.GetBytes(payload, "duration").String(), Size: "1280x720",
	}
	return s.task, nil
}

func (s *seedanceHandlerTaskStore) Lookup(_ context.Context, key *service.APIKey, id string) (*service.SeedanceQueueTask, error) {
	if s.task == nil || id != s.task.ID || key.ID != s.task.APIKeyID || key.UserID != s.task.UserID || key.GroupID == nil || *key.GroupID != s.task.GroupID {
		return nil, service.ErrSeedanceQueueTaskNotFound
	}
	return s.task, nil
}

func (s *seedanceHandlerTaskStore) OpenContent(ctx context.Context, key *service.APIKey, id string) (*http.Response, error) {
	task, err := s.Lookup(ctx, key, id)
	if err != nil {
		return nil, err
	}
	if task.State != "completed" {
		return nil, service.ErrSeedanceQueueContentPending
	}
	return &http.Response{Header: http.Header{"Content-Type": {"video/mp4"}}, Body: io.NopCloser(strings.NewReader("mp4")), ContentLength: 3}, nil
}

func (s *seedanceHandlerTaskStore) ReplayYY(ctx context.Context, key *service.APIKey, model string, payload []byte, idem string) (*service.SeedanceQueueTask, error) {
	if s.task == nil || !strings.HasPrefix(s.task.ID, service.YYVideoTaskPrefix) {
		return nil, nil
	}
	return s.Replay(ctx, key, model, payload, idem)
}

func (s *seedanceHandlerTaskStore) SubmitYY(ctx context.Context, key *service.APIKey, account *service.Account, subscription *service.UserSubscription, model, billingModel, upstreamModel string, payload []byte, idem string) (*service.SeedanceQueueTask, error) {
	task, err := s.Submit(ctx, key, account, subscription, model, billingModel, upstreamModel, payload, idem)
	if err == nil {
		task.ID = service.YYVideoTaskPrefix + "test"
		task.Seconds = gjson.GetBytes(payload, "duration_seconds").String()
	}
	return task, err
}

func seedanceVideoContext(method, path, body string) (*gin.Context, *httptest.ResponseRecorder, *service.APIKey) {
	c, w := grokMediaSlotContext(context.Background(), method == http.MethodPost)
	c.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	id := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/videos/"), "/content")
	c.Params = gin.Params{{Key: "request_id", Value: id}}
	key, _ := middleware.GetAPIKeyFromContext(c)
	key.Group.Platform = service.PlatformOpenAI
	price := 0.5
	key.Group.ModelPricing = []service.ChannelModelPricing{{
		Models: []string{"seedance-2.5", "seedance-2.5-pro"}, BillingMode: service.BillingModePerRequest, PerRequestPrice: &price,
	}}
	return c, w, key
}

func TestSeedanceQueueVideoHandlers(t *testing.T) {
	const body = `{"model":"seedance-2.5-pro","prompt":"waves","seconds":"6","size":"1280x720","image_urls":["https://assets.example/img.jpg"],"audios":["https://assets.example/wave.mp3"]}`
	h, slots, _, upstream := newGrokMediaSlotHandlerWithCapabilities(t, false, false, []string{"seedance_queue"}, service.PlatformOpenAI)
	store := &seedanceHandlerTaskStore{}
	h.seedanceQueue = store
	c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", body)
	key.Group.Platform = service.PlatformComposite
	c.Request.Header.Set("Idempotency-Key", "retry-1")
	h.GrokVideoGeneration(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.NotNil(t, store.task)
	require.Positive(t, store.task.AccountID)
	require.Equal(t, "seedance-2.5-pro", store.task.BillingModel)
	require.Equal(t, store.task.Model, store.task.UpstreamModel)
	require.JSONEq(t, `{"prompt":"waves","duration":6,"aspect_ratio":"16:9","resolution":"720p","image_size":"1280x720","images":["https://assets.example/img.jpg"],"audios":["https://assets.example/wave.mp3"]}`, string(store.task.Payload))
	id := gjson.GetBytes(w.Body.Bytes(), "id").String()
	require.Equal(t, store.task.ID, id)
	require.Equal(t, "video", gjson.GetBytes(w.Body.Bytes(), "object").String())
	require.Equal(t, "queued", gjson.GetBytes(w.Body.Bytes(), "status").String())
	require.Equal(t, "6", gjson.GetBytes(w.Body.Bytes(), "seconds").String())
	require.Zero(t, upstream.calls, "Seedance jobs must use the durable task service")
	slots.assertReleased(t)

	path := "/v1/videos/" + id
	c, w, _ = seedanceVideoContext(http.MethodGet, path+"/content", "")
	h.GrokVideoContent(c)
	require.Equal(t, http.StatusConflict, w.Code)
	completed := time.Now()
	store.task.State, store.task.CompletedAt = "completed", &completed
	c, w, _ = seedanceVideoContext(http.MethodGet, path, "")
	h.GrokVideoStatus(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "completed", gjson.GetBytes(w.Body.Bytes(), "status").String())
	require.Equal(t, int64(100), gjson.GetBytes(w.Body.Bytes(), "progress").Int())
	require.Equal(t, completed.Unix(), gjson.GetBytes(w.Body.Bytes(), "completed_at").Int())
	c, w, _ = seedanceVideoContext(http.MethodGet, path+"/content", "")
	h.GrokVideoContent(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "mp4", w.Body.String())
	require.Equal(t, "video/mp4", w.Header().Get("Content-Type"))
	for _, suffix := range []string{"", "/content"} {
		c, w, key = seedanceVideoContext(http.MethodGet, path+suffix, "")
		key.ID++
		if suffix == "" {
			h.GrokVideoStatus(c)
		} else {
			h.GrokVideoContent(c)
		}
		require.Equal(t, http.StatusNotFound, w.Code)
	}

	// An earlier submit remains replayable after both its price and eligible account disappear.
	other, replaySlots, _, _ := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	other.seedanceQueue = store
	c, w, key = seedanceVideoContext(http.MethodPost, "/v1/videos", body)
	key.Group.ModelPricing = nil
	c.Request.Header.Set("Idempotency-Key", "retry-1")
	other.GrokVideoGeneration(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, id, gjson.GetBytes(w.Body.Bytes(), "id").String())
	require.Zero(t, replaySlots.acquired)

	c, w, _ = seedanceVideoContext(http.MethodPost, "/v1/videos", strings.Replace(body, "waves", "clouds", 1))
	c.Request.Header.Set("Idempotency-Key", "retry-1")
	other.GrokVideoGeneration(c)
	require.Equal(t, http.StatusConflict, w.Code)
	require.Equal(t, 1, store.submits)
	replaySlots.assertReleased(t)
}

func TestSeedanceQueueVideoAdmission(t *testing.T) {
	h, slots, _, upstream := newGrokMediaSlotHandlerWithCapabilities(t, false, false, []string{"seedance_queue"}, service.PlatformOpenAI)
	store := &seedanceHandlerTaskStore{}
	h.seedanceQueue = store
	const valid = `{"model":"seedance-2.5","prompt":"waves"}`
	for _, tc := range []struct {
		name, body string
		change     func(*service.Group)
		status     int
	}{
		{name: "invalid Pro reference duration", body: `{"model":"seedance-2.5-pro","prompt":"waves","videos":["https://assets.example/source.mp4"],"duration":4}`, status: http.StatusBadRequest},
		{name: "generation disabled", body: valid, change: func(g *service.Group) { g.AllowImageGeneration = false }, status: http.StatusForbidden},
		{name: "model excluded", body: valid, change: func(g *service.Group) {
			g.ModelAllowlist = service.GroupModelAllowlist{Enabled: true, Models: []string{"seedance-2.5-pro"}}
		}, status: http.StatusForbidden},
		{name: "wrong group platform", body: valid, change: func(g *service.Group) { g.Platform = service.PlatformGrok }, status: http.StatusForbidden},
		{name: "no tariff", body: valid, change: func(g *service.Group) { g.ModelPricing = nil }, status: http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, w, key := seedanceVideoContext(http.MethodPost, "/v1/videos", tc.body)
			if tc.change != nil {
				tc.change(key.Group)
			}
			h.GrokVideoGeneration(c)
			require.Equal(t, tc.status, w.Code, w.Body.String())
			require.Zero(t, store.submits)
			require.Zero(t, upstream.calls)
			slots.assertReleased(t)
		})
	}
	ark, _, _, _ := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	ark.seedanceQueue = store
	c, w, _ := seedanceVideoContext(http.MethodPost, "/v1/videos", valid)
	ark.GrokVideoGeneration(c)
	require.Equal(t, http.StatusServiceUnavailable, w.Code, w.Body.String())
	require.Equal(t, "video_no_eligible_account", gjson.GetBytes(w.Body.Bytes(), "error.code").String())
	require.Equal(t, "video_no_eligible_account", gjson.GetBytes(w.Body.Bytes(), "error.type").String())
	require.Equal(t, gjson.False, gjson.GetBytes(w.Body.Bytes(), "error.submitted").Type)
	require.NotContains(t, w.Body.String(), "Seedance")
	require.Zero(t, store.submits)
}

func TestPublicVideoTaskFailureAndDownloadError(t *testing.T) {
	const detail = "YY2IMG http://private-host.example upstream account 901 credentials unavailable"
	id := service.YYVideoTaskPrefix + "test"
	c, w, key := seedanceVideoContext(http.MethodGet, "/v1/videos/"+id, "")
	h, _, _, _ := newGrokMediaSlotHandler(t, false, false, service.PlatformOpenAI)
	store := &seedanceHandlerTaskStore{task: &service.SeedanceQueueTask{ID: id, APIKeyID: key.ID, UserID: key.UserID, GroupID: *key.GroupID,
		State: "failed", Model: "muse-video", ErrorCode: "yy2img_account_failed", Error: detail}}
	h.seedanceQueue = store
	h.GrokVideoStatus(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "failed", gjson.GetBytes(w.Body.Bytes(), "status").String())
	require.Equal(t, "video_generation_failed", gjson.GetBytes(w.Body.Bytes(), "error.code").String())
	require.Equal(t, "muse-video", gjson.GetBytes(w.Body.Bytes(), "model").String())
	require.NotContains(t, w.Body.String(), "YY2IMG")
	require.NotContains(t, w.Body.String(), "private-host")
	require.Equal(t, detail, store.task.Error, "operator diagnostics stay available")
	store.task.SubmissionStarted, store.task.SubmissionHTTPStatus = true, 422
	store.task.SubmissionDiagnostic = "upstream_http_error"
	store.task.BillingState = service.VideoTaskBillingNotCharged
	store.task.SubmissionErrorCode, store.task.SubmissionTraceID = "plugin_request_invalid", "trace-operator-only"
	c, w, _ = seedanceVideoContext(http.MethodGet, "/v1/videos/"+id, "")
	h.GrokVideoStatus(c)
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, id, gjson.GetBytes(w.Body.Bytes(), "id").String())
	require.Equal(t, service.VideoSubmissionRejectedCode, gjson.GetBytes(w.Body.Bytes(), "error.code").String())
	require.False(t, gjson.GetBytes(w.Body.Bytes(), "error.submitted").Exists())
	require.NotContains(t, w.Body.String(), "plugin_request_invalid")
	require.NotContains(t, w.Body.String(), "trace-operator-only")
	require.NotContains(t, w.Body.String(), "private-host")
	c, w, _ = seedanceVideoContext(http.MethodGet, "/v1/videos/"+id+"/content", "")
	h.seedanceQueueError(c, &service.SeedanceQueueHTTPError{StatusCode: http.StatusBadGateway, Message: detail})
	require.Equal(t, http.StatusBadGateway, w.Code)
	require.Equal(t, "video_service_unavailable", gjson.GetBytes(w.Body.Bytes(), "error.code").String())
	require.False(t, gjson.GetBytes(w.Body.Bytes(), "error.submitted").Exists())
	require.NotContains(t, w.Body.String(), "private-host")
}
