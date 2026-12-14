//go:build unit

package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestBananaNativePlan(t *testing.T) {
	for _, tc := range []struct {
		name, model, body, size string
		units                   int
	}{
		{"default", banana3Model, `{}`, "2K", 1},
		{"legacy fixed 8K", banana3Legacy8K, `{}`, "8K", 1},
		{"default layers", banana3Model, `{"layer":true}`, "2K", 4},
		{"generation alias", banana3Model, `{"generationConfig":{"layer":true,"imageConfig":{"layerMaxCount":3,"imageSize":"4K"}}}`, "4K", 3},
		{"clamped", banana3Model, `{"generationConfig":{"imageConfig":{"layer":true,"layer_max_count":7,"imageSize":"8K","aspectRatio":"8:1"}}}`, "8K", 6},
		{"svg defaults to 1K", banana3Model, `{"contents":[{"role":"user","parts":[{"text":"sign"}]}],"generationConfig":{"imageConfig":{"task":"SVG_LAYERING"}}}`, "1K", 2},
		{"no layer switch", banana3Model, `{"generationConfig":{"imageConfig":{"layerMaxCount":3}}}`, "", 0},
		{"fraction", banana3Model, `{"generationConfig":{"imageConfig":{"layer":true,"layerMaxCount":2.5}}}`, "", 0},
		{"legacy layer", banana3Legacy8K, `{"layer":true}`, "", 0},
		{"invalid ratio", banana3Model, `{"generationConfig":{"imageConfig":{"aspectRatio":"7:9"}}}`, "", 0},
		{"invalid size", banana3Model, `{"generationConfig":{"imageConfig":{"imageSize":"16K"}}}`, "", 0},
		{"svg 8K", banana3Model, `{"contents":[{"role":"user"}],"generationConfig":{"imageConfig":{"task":"SVG_LAYERING","imageSize":"8K"}}}`, "", 0},
		{"svg multi turn", banana3Model, `{"contents":[{},{}],"generationConfig":{"imageConfig":{"task":"SVG_LAYERING"}}}`, "", 0},
		{"svg plus layer", banana3Model, `{"layer":true,"contents":[{}],"generationConfig":{"imageConfig":{"task":"SVG_LAYERING"}}}`, "", 0},
		{"unsupported format", banana3Model, `{"response_format":"base64"}`, "", 0},
		{"missing mask", banana3Model, `{"contents":[{"parts":[{"imageMetadata":{"referenceType":"BASE_IMAGE"}}]}]}`, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := InspectGeminiImageRequest(nil, []byte(tc.body), GeminiImageCapabilities(tc.model))
			if tc.units == 0 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.units, plan.Units)
			require.Equal(t, tc.size, plan.Size)
		})
	}
}

func TestBananaNativeForwardAndBilling(t *testing.T) {
	const jpeg = `{"fileData":{"mimeType":"image/jpeg","fileUri":"https://cdn.example/bg.jpg"}}`
	const png = `{"inline_data":{"mime_type":"image/png","data":"aGk="}}`
	const svg = `{"fileData":{"mimeType":"image/svg+xml","fileUri":"https://cdn.example/layers.svg"}}`
	const prompt = `{"contents":[{"role":"user","parts":[{"text":"paper illustration"}]}],"response_format":"url","generationConfig":{"imageConfig":`
	const config8K = `{"imageSize":"8K","aspectRatio":"16:9","layer":true,"layer_max_count":4}`
	const svgConfig = `{"imageSize":"4K","task":"SVG_LAYERING"}`
	sse := func(parts ...string) string {
		var b strings.Builder
		for _, part := range parts {
			_, _ = b.WriteString("data: " + geminiImageResponse(part) + "\n\n")
		}
		return b.String() + "data: [DONE]\n\n"
	}
	for _, tc := range []struct {
		name, model, cfg, response, size string
		count                            int
	}{
		{"fewer layers than requested", banana3Model, config8K, geminiImageResponse(jpeg + `,{"text":"![image](https://cdn.example/bg.jpg)"},` + png), "8K", 2},
		{"single SVG without preview", banana3Model, svgConfig, geminiImageResponse(svg), "4K", 2},
		{"SVG and preview", banana3Model, svgConfig, geminiImageResponse(png + "," + svg), "4K", 2},
		{"SVG missing", banana3Model, svgConfig, geminiImageResponse(png), "4K", 0},
		{"blocked response", banana3Model, config8K, `{"promptFeedback":{"blockReason":"SAFETY"}}`, "8K", 0},
		{"legacy", banana3Legacy8K, `{}`, geminiImageResponse(jpeg), "8K", 1},
		{"incremental SSE", banana3Model, config8K, sse(jpeg, png), "8K", 2},
		{"cumulative SSE", banana3Model, config8K, sse(jpeg, jpeg+","+png, jpeg+","+png), "8K", 2},
		{"prompt layers", banana3Model, `{}`, geminiImageResponse(png + "," + png), "2K", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contentType, action, stream := "application/json", "generateContent", false
			if strings.HasPrefix(tc.response, "data:") {
				contentType, action, stream = "text/event-stream", "streamGenerateContent", true
			}
			svc := newGeminiSignalService(contentType, tc.response)
			c, rec := newGeminiNativeTestContext(t)
			account := geminiSignalTestAccount()
			account.Credentials["model_mapping"] = map[string]any{"paint": tc.model}
			body := []byte(prompt + tc.cfg + "}}")
			result, err := svc.ForwardNative(context.Background(), c, account, "paint", action, stream, body)
			require.NoError(t, err)
			require.Equal(t, tc.count, result.ImageCount)
			ApplyForwardImageBillingResolution(result)
			require.Equal(t, tc.size, result.ImageSize)
			require.Equal(t, tc.response, rec.Body.String())
			up, ok := svc.httpUpstream.(*geminiCompatHTTPUpstreamStub)
			require.True(t, ok)
			require.Equal(t, 1, up.calls)
			require.Equal(t, "/v1beta/models/"+tc.model+":"+action, up.lastReq.URL.Path)
			sent, err := io.ReadAll(up.lastReq.Body)
			require.NoError(t, err)
			require.JSONEq(t, string(body), string(sent))
			base, eight := 0.12, 0.35
			group := &Group{ID: 83, Platform: PlatformGemini, ModelPricing: []ChannelModelPricing{{
				Models: []string{tc.model}, BillingMode: BillingModeImage, PerRequestPrice: &base, Intervals: []PricingInterval{{TierLabel: "8k", PerRequestPrice: &eight}},
			}}}
			key := &APIKey{Group: group, GroupID: &group.ID}
			billing := NewBillingService(&config.Config{}, nil)
			gateway := &GatewayService{billingService: billing, resolver: &ModelPricingResolver{billingService: billing}}
			quote, err := buildImageStudioPricing(context.Background(), billing, gateway.resolver, key, tc.model, 0.5)
			require.NoError(t, err)
			price := base
			if tc.size == "8K" {
				price = eight
			}
			require.InDelta(t, price*0.5, quote.Tiers[tc.size].UnitPrice, 1e-8)
			cost := gateway.calculateRecordUsageCost(context.Background(), result, key, tc.model, 0.5, 0.5, time.Time{})
			require.InDelta(t, price*0.5*float64(tc.count), cost.ActualCost, 1e-8)
		})
	}
}

func TestBananaImageCatalogAndGate(t *testing.T) {
	group := &Group{ID: 70, Platform: PlatformGemini}
	svc := &GatewayService{accountRepo: &modelsListAccountRepoStub{byGroup: map[int64][]Account{group.ID: {
		{Platform: PlatformGemini, Credentials: map[string]any{"model_mapping": map[string]any{"art": banana3Model, "legacy": banana3Legacy8K, "simple": "gemini-3-pro-image"}}},
	}}}}
	models, err := svc.ImageStudioModels(context.Background(), group, PlatformGemini, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"art", "legacy", "simple"}, imageStudioModelIDs(models))
	require.Equal(t, 6, models[0].Capabilities.MaxLayers)
	require.True(t, models[0].Capabilities.MaskEditing)
	require.True(t, models[0].Capabilities.SVGLayering)
	require.Contains(t, models[0].Capabilities.AspectRatios, "8:1")
	require.Equal(t, []string{"8K"}, models[1].Capabilities.Resolutions)
	require.Nil(t, models[2].Capabilities)
	require.True(t, GeminiImageGenerationDenied(group, nil, "models/"+banana3Model))
	require.True(t, GeminiImageGenerationDenied(group, nil, banana3Legacy8K))
	svc.billingService = NewBillingService(&config.Config{}, nil)
	group.RateMultiplier = 1
	quote, err := svc.ImageStudioPricing(context.Background(), &APIKey{Group: group, GroupID: &group.ID}, "art")
	require.NoError(t, err)
	require.Contains(t, quote.Tiers, "8K")
	quote, err = svc.ImageStudioPricing(context.Background(), &APIKey{Group: group, GroupID: &group.ID}, "simple")
	require.NoError(t, err)
	require.NotContains(t, quote.Tiers, "8K")
}

func TestBananaCatalogFallbackRespectsAccountAndGroup(t *testing.T) {
	for _, tc := range []struct {
		host                     string
		mapping, allowlist, want bool
	}{
		{"router.yy2img.ai", false, false, true},
		{"router.yy2img.ai", true, false, false},
		{"router.yy2img.ai", false, true, false},
		{"other.example", false, false, false},
	} {
		group := &Group{ID: 87, Platform: PlatformGemini, ModelAllowlist: GroupModelAllowlist{Enabled: tc.allowlist, Models: []string{"gemini-3-pro-image"}}}
		account := geminiSignalTestAccount()
		account.Credentials["base_url"] = "https://" + tc.host + "/"
		if tc.mapping {
			account.Credentials["model_mapping"] = map[string]any{"gemini-3-pro-image": "gemini-3-pro-image"}
		}
		svc := &GatewayService{accountRepo: &modelsListAccountRepoStub{byGroup: map[int64][]Account{group.ID: {*account}}}}
		models, err := svc.ImageStudioModels(context.Background(), group, PlatformGemini, nil)
		require.NoError(t, err)
		require.Equal(t, tc.want, len(models) > 0 && models[0].ID == banana3Model)
	}
}

func TestBananaInflightUsesSelectedTierAndTarget(t *testing.T) {
	groupID := int64(41)
	svc := newInflightEstimateGateway(t, nil)
	svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, banana3Model, 0.11)
	cache, ok := svc.resolver.channelService.cache.Load().(*channelCache)
	require.True(t, ok)
	price := 0.38
	cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: banana3Model}].Intervals = []PricingInterval{{TierLabel: "8K", PerRequestPrice: &price}}
	key := &APIKey{User: &User{ID: 1}, GroupID: &groupID, Group: &Group{ID: groupID, Platform: PlatformGemini, RateMultiplier: 1}}
	for size, unit := range map[string]float64{"8K": price, "2K": 0.11} {
		estimate, priced := svc.EstimateInflightReservation(context.Background(), key, InflightEstimateRequest{Model: banana3Model, Kind: InflightEstimateImage, Units: 4, ImageSize: size})
		require.True(t, priced)
		require.InDelta(t, 4*unit, estimate, 1e-10)
	}
}

func TestBananaChatImages(t *testing.T) {
	t.Run("reject silent downgrade", func(t *testing.T) {
		svc := newGeminiSignalService("application/json", "{}")
		c, rec := newGeminiNativeTestContext(t)
		_, err := svc.ForwardAsChatCompletions(context.Background(), c, geminiSignalTestAccount(),
			[]byte(`{"model":"gemini-nano-banana-3","size":"8K","messages":[{"role":"user","content":"draw"}]}`))
		require.Error(t, err)
		require.Equal(t, 400, rec.Code)
	})
	const file = `{"fileData":{"mimeType":"image/jpeg","fileUri":"https://cdn.example/out.jpg"}}`
	const markdown = "![image](https://cdn.example/out.jpg)"
	for _, tc := range []struct {
		name, response, expected string
		stream                   bool
	}{
		{"file only", geminiImageResponse(file), markdown, false},
		{"file with markdown", geminiImageResponse(file + `,{"text":"` + markdown + `"}`), markdown, false},
		{"streamed data", "data: " + geminiImageResponse(`{"inlineData":{"mimeType":"image/png","data":"aGk="}}`) + "\n\ndata: [DONE]\n\n", "![image](data:image/png;base64,aGk=)", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newGeminiSignalService("application/json", tc.response)
			c, rec := newGeminiNativeTestContext(t)
			body := `{"model":"gemini-nano-banana-3-8k","messages":[{"role":"user","content":[{"type":"text","text":"draw"},{"type":"image_url","image_url":{"url":"https://cdn.example/ref.png"}},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGk="}}]}]`
			if tc.stream {
				body += `,"stream":true`
			}
			result, err := svc.ForwardAsChatCompletions(context.Background(), c, geminiSignalTestAccount(), []byte(body+"}"))
			require.NoError(t, err)
			require.Equal(t, 1, result.ImageCount)
			require.Equal(t, "8K", result.ImageSize)
			up, ok := svc.httpUpstream.(*geminiCompatHTTPUpstreamStub)
			require.True(t, ok)
			sent, err := io.ReadAll(up.lastReq.Body)
			require.NoError(t, err)
			require.Equal(t, "https://cdn.example/ref.png", gjson.GetBytes(sent, "contents.0.parts.1.fileData.fileUri").Str)
			require.Equal(t, "aGk=", gjson.GetBytes(sent, "contents.0.parts.2.inlineData.data").Str)
			require.Equal(t, 1, strings.Count(rec.Body.String(), tc.expected), rec.Body.String())
		})
	}
}

func TestBananaSVGStorageAndPreview(t *testing.T) {
	svg := []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><g id="text"/></svg>`)
	store := &fakeImageStorage{}
	uploader := NewImageResultUploader(store, "art/", 0, newStaticImageDownloadClient("image/jpeg", pngBytes))
	data := json.RawMessage(`{"data":[{"mime_type":"image/svg+xml","b64_json":"` + base64.StdEncoding.EncodeToString(svg) + `"},{"mime_type":"image/jpeg","url":"https://cdn.example/preview.jpg"}]}`)
	out, err := uploader.Rewrite(context.Background(), "abc", data)
	require.NoError(t, err)
	require.NotContains(t, string(out), "b64_json")
	require.Len(t, store.saved, 2)
	require.Equal(t, "art/abc-0.svg", store.saved[0].key)
	require.Equal(t, "image/svg+xml", store.saved[0].contentType)
	require.Equal(t, svg, store.saved[0].data)
	require.Equal(t, "image/png", gjson.GetBytes(out, "data.1.mime_type").Str)
	require.Equal(t, "https://cdn.test/art/abc-1.png", firstImageTaskURL(out))
}
