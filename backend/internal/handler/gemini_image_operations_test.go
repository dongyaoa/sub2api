//go:build unit

package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const studioBananaModel = "gemini-nano-banana-3"

func studioTestPNG(t *testing.T, width, height int, white bool) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, width, height))
	if white {
		img.Set(0, 0, color.White)
	}
	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, img))
	return data.Bytes()
}

func TestBananaStudioRequests(t *testing.T) {
	const generate = "/v1/images/generations/async"
	for _, tc := range []struct{ name, model, fields, wantError string }{
		{"other gemini cannot silently downscale", "gemini-3.1-flash-image", `"resolution":"8K"`, "does not support"},
		{"other gemini cannot silently ignore layers", "gemini-nano-banana-2.1", `"layer":true`, "does not support"},
		{"legacy no fields", studioBananaModel + "-8k", `"layer":true`, "layer field"},
		{"SVG 8K rejected", studioBananaModel, `"task":"SVG_LAYERING","size":"8K"`, "unsupported imageSize"},
		{"invalid count", studioBananaModel, `"layer":true,"layer_max_count":1`, "at least 2"},
		{"count requires switch", studioBananaModel, `"layerMaxCount":3`, "layer=true"},
		{"non-integer count", studioBananaModel, `"layer":true,"layer_max_count":2.2`, "invalid"},
		{"SVG with layers", studioBananaModel, `"layer":true,"task":"SVG_LAYERING"`, "cannot be combined"},
		{"invalid URL", studioBananaModel, `"image_urls":["data:text/plain,A"]`, "HTTP(S)"},
		{"invalid response format", studioBananaModel, `"response_format":"png"`, "response_format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := buildGeminiStudioImageRequest(generate, "application/json", []byte(`{"model":"`+tc.model+`","prompt":"draw",`+tc.fields+`}`))
			require.ErrorContains(t, err, tc.wantError)
		})
	}
	input, err := parseGeminiStudioInput(generate, "application/json", []byte(`{"model":"gemini-nano-banana-3","prompt":"draw","resolution":"8k","aspect_ratio":"8:1","layer":true,"layerMaxCount":10,"image_urls":["https://example.com/1.png?sig=test","https://example.com/2.webp"]}`))
	require.NoError(t, err)
	native, err := input.build(nil, service.GeminiImageCapabilities(input.metadata.Model))
	require.NoError(t, err)
	require.Equal(t, "url", gjson.GetBytes(native, "response_format").Str)
	require.Equal(t, "image/png", gjson.GetBytes(native, "contents.0.parts.0.fileData.mimeType").Str)
	require.Equal(t, "image/webp", gjson.GetBytes(native, "contents.0.parts.1.fileData.mimeType").Str)
	require.JSONEq(t, `{"layer":true,"layer_max_count":6,"imageSize":"8K","aspectRatio":"8:1"}`, gjson.GetBytes(native, "generationConfig.imageConfig").Raw)
	require.Equal(t, 6, input.metadata.LayerMaxCount)
	require.Equal(t, 1, input.metadata.Quantity)
}

func TestBananaStudioMask(t *testing.T) {
	base := studioTestPNG(t, 3, 2, true)
	for _, tc := range []struct {
		name, size string
		mask       []byte
		bad        bool
	}{
		{"automatic size", "", studioTestPNG(t, 6, 4, true), false},
		{"explicit size", "4K", base, false},
		{"8K rejected", "8K", base, true},
		{"all black", "2K", studioTestPNG(t, 3, 2, false), true},
		{"wrong ratio", "1K", studioTestPNG(t, 3, 3, true), true},
		{"invalid file", "1K", []byte("not a mask"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			require.NoError(t, w.WriteField("model", studioBananaModel))
			require.NoError(t, w.WriteField("prompt", "replace the vase"))
			require.NoError(t, w.WriteField("resolution", tc.size))
			for _, f := range []struct {
				name string
				data []byte
			}{{"mask", tc.mask}, {"image", base}} {
				p, err := w.CreateFormFile(f.name, f.name+".png")
				require.NoError(t, err)
				_, err = p.Write(f.data)
				require.NoError(t, err)
			}
			require.NoError(t, w.Close())
			_, native, err := buildGeminiStudioImageRequest("/v1/images/edits/async", w.FormDataContentType(), buf.Bytes())
			if tc.bad {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "BASE_IMAGE", gjson.GetBytes(native, "contents.0.parts.0.imageMetadata.referenceType").Str)
			require.Equal(t, "MASK", gjson.GetBytes(native, "contents.0.parts.1.imageMetadata.referenceType").Str)
			require.Equal(t, base64.StdEncoding.EncodeToString(tc.mask), gjson.GetBytes(native, "contents.0.parts.1.inlineData.data").Str)
			require.Equal(t, tc.size, gjson.GetBytes(native, "generationConfig.imageConfig.imageSize").Str)
			require.False(t, gjson.GetBytes(native, "generationConfig.imageConfig.aspectRatio").Exists())
		})
	}
}

type studioOutputStore struct{}

func (studioOutputStore) Save(_ context.Context, key, _ string, _ []byte) (string, error) {
	return "https://our-cdn.example/" + key, nil
}

func studioGateway(t *testing.T, tasks *service.ImageTaskService, upstream service.HTTPUpstream) (*gin.Engine, *compositePoolUsageLogRepo) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{RunMode: config.RunModeSimple}
	price, eight := 0.1, 0.25
	group := &service.Group{ID: 3, Platform: service.PlatformGemini, AllowImageGeneration: true, RateMultiplier: 1, Hydrated: true, Status: service.StatusActive,
		ModelPricing: []service.ChannelModelPricing{{Models: []string{studioBananaModel}, BillingMode: service.BillingModeImage, PerRequestPrice: &price,
			Intervals: []service.PricingInterval{{TierLabel: "8K", PerRequestPrice: &eight}}}}}
	account := &service.Account{ID: 11, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Status: service.StatusActive, Schedulable: true, Concurrency: 2,
		Credentials:   map[string]any{"api_key": "test-key", "base_url": "https://router.yy2img.ai"},
		AccountGroups: []service.AccountGroup{{AccountID: 11, GroupID: group.ID}}}
	cache := &platformScopedSchedulerCache{fakeSchedulerCache{accounts: []*service.Account{account}}}
	usage := &compositePoolUsageLogRepo{}
	billing := service.NewBillingService(cfg, nil)
	gateway := service.NewGatewayService(nil, &fakeGroupRepo{group: group}, usage, nil, nil, nil, nil, nil, cfg,
		service.NewSchedulerSnapshotService(cache, nil, nil, nil, nil), nil, billing, nil, nil, nil, upstream,
		service.NewDeferredService(nil, nil, 0), nil, nil, nil, nil, nil, nil, nil, service.NewModelPricingResolver(nil, billing), nil, nil, nil)
	billingCache := service.NewBillingCacheService(nil, nil, nil, nil, nil, nil, cfg, nil)
	t.Cleanup(billingCache.Stop)
	h := NewAsyncImageHandler(tasks, &OpenAIGatewayHandler{})
	h.gemini = &GatewayHandler{gatewayService: gateway, billingCacheService: billingCache, cfg: cfg,
		geminiCompatService: service.NewGeminiMessagesCompatService(nil, nil, nil, nil, nil, nil, upstream, nil, cfg),
		concurrencyHelper:   NewConcurrencyHelper(service.NewConcurrencyService(&fakeConcurrencyCache{}), SSEPingFormatNone, 0)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.Group, group))
		c.Set(string(middleware2.ContextKeyAPIKey), &service.APIKey{ID: 9, UserID: 7, GroupID: &group.ID, Group: group, User: &service.User{ID: 7, Concurrency: 5, Balance: 100}})
		c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 7, Concurrency: 5})
	})
	router.POST("/v1/images/generations/async", h.Submit)
	router.POST("/v1/images/edits/async", h.Submit)
	router.GET("/v1/images/tasks/:task_id", h.Get)
	router.POST("/v1beta/models/*modelAction", h.gemini.GeminiV1BetaModels)
	router.POST("/v1/chat/completions", h.gemini.ChatCompletions)
	return router, usage
}

func TestBananaStudioAsyncOffloadAndHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	data := studioTestPNG(t, 4, 4, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	tasks := service.NewImageTaskServiceWithUploader(&asyncImageMemoryStore{tasks: make(map[string]*service.ImageTaskRecord)}, service.NewImageResultUploader(studioOutputStore{}, "images/", 0, server.Client()), time.Hour, time.Minute)
	upstream := &compositePoolFakeUpstream{respond: func(_ compositePoolUpstreamCall, _ int) *http.Response {
		body := `{"candidates":[{"content":{"parts":[
			{"fileData":{"mimeType":"image/png","fileUri":"` + server.URL + `/a.png"}},
			{"text":"![image](https://other.example/duplicate)"},
			{"inlineData":{"mimeType":"image/png","data":"` + base64.StdEncoding.EncodeToString(data) + `"}},
			{"file_data":{"mime_type":"image/png","file_uri":"` + server.URL + `/c.png"}}
		 ]}}]}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
	}}
	router, usage := studioGateway(t, tasks, upstream)
	req := httptest.NewRequest("POST", "/v1/images/generations/async", strings.NewReader(`{"model":"gemini-nano-banana-3","prompt":"paper flowers","n":1,"layer":true,"layer_max_count":4,"resolution":"8K","aspect_ratio":"4:5"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusAccepted, rec.Code, rec.Body.String())
	id := gjson.Get(rec.Body.String(), "task_id").Str
	owner := service.ImageTaskOwner{UserID: 7, APIKeyID: 9}
	require.Eventually(t, func() bool {
		task, err := tasks.Get(context.Background(), owner, id)
		return err == nil && task.Status != service.ImageTaskStatusProcessing
	}, time.Second*3, time.Millisecond*10)
	task, err := tasks.Get(context.Background(), owner, id)
	require.NoError(t, err)
	require.Equal(t, service.ImageTaskStatusCompleted, task.Status, string(task.Error))
	require.True(t, task.Metadata.Layer)
	require.Equal(t, 4, task.Metadata.LayerMaxCount)
	require.Equal(t, "8K", task.Metadata.Resolution)
	require.Len(t, gjson.GetBytes(task.Result, "data").Array(), 3)
	require.Equal(t, "https://our-cdn.example/images/"+id+"-0.png", task.ImageURL)
	require.NotContains(t, string(task.Result), "b64_json")
	require.NotContains(t, string(task.Result), "other.example")
	require.NotContains(t, string(task.Result), server.URL)
	calls := upstream.snapshot()
	require.Len(t, calls, 1)
	require.Equal(t, "/v1beta/models/gemini-nano-banana-3:generateContent", calls[0].Path)
	require.Contains(t, string(calls[0].Body), `"layer_max_count":4`)
	logs := usage.snapshot()
	require.Len(t, logs, 1)
	require.Equal(t, 3, logs[0].ImageCount)
	require.Equal(t, "8K", *logs[0].ImageSize)
	require.InDelta(t, 0.75, logs[0].ActualCost, 1e-8)
	list, err := tasks.List(context.Background(), owner, 10)
	require.NoError(t, err)
	require.Equal(t, task.Metadata, list[0].Metadata)
	require.JSONEq(t, string(task.Result), string(list[0].Result))
}

func TestBananaStudioSVGRequiresOriginal(t *testing.T) {
	preview := []byte(`{"candidates":[{"content":{"parts":[{"fileData":{"mimeType":"image/png","fileUri":"https://cdn.example/preview.png"}}]}}]}`)
	_, err := normalizeGeminiStudioImageResponse(preview, true)
	require.ErrorContains(t, err, "without the layered SVG")
	body := []byte(`{"candidates":[{"content":{"parts":[{"text":"layers"},{"fileData":{"mimeType":"image/svg+xml","fileUri":"https://cdn.example/result.svg"}},{"inlineData":{"mimeType":"image/png","data":"YWJj"}}]}}]}`)
	out, err := normalizeGeminiStudioImageResponse(body, true)
	require.NoError(t, err)
	require.Equal(t, "image/svg+xml", gjson.GetBytes(out, "data.0.mime_type").Str)
	require.Equal(t, "image/png", gjson.GetBytes(out, "data.1.mime_type").Str)
}
