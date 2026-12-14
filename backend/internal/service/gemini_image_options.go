package service

import (
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"strings"

	"github.com/cespare/xxhash/v2"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	_ "golang.org/x/image/webp"
)

// GeminiImagePlan is shared by admission, studio validation and final billing.
// Units estimates a single native call, never a number of upstream calls.
type GeminiImagePlan struct {
	Size  string
	Units int
	Layer bool
	SVG   bool
	Mask  bool
}

// InspectGeminiImageRequest validates the same body at async submission,
// balance reservation and forwarding. Cache successful validation on this
// request so a 20 MP mask is decoded once, including across retries.
func InspectGeminiImageRequest(c *gin.Context, body []byte, profile *ImageStudioCapabilities) (GeminiImagePlan, error) {
	if c == nil || profile == nil {
		return inspectGeminiImageRequest(body, profile)
	}
	const key = "gemini_image_plan"
	type inspected struct {
		profile *ImageStudioCapabilities
		hash    uint64
		plan    GeminiImagePlan
	}
	hash := xxhash.Sum64(body)
	if value, ok := c.Get(key); ok {
		if cached, ok := value.(inspected); ok && cached.profile == profile && cached.hash == hash {
			return cached.plan, nil
		}
	}
	plan, err := inspectGeminiImageRequest(body, profile)
	if err == nil {
		c.Set(key, inspected{profile, hash, plan})
	}
	return plan, err
}

func inspectGeminiImageRequest(body []byte, profile *ImageStudioCapabilities) (GeminiImagePlan, error) {
	generation := gjson.GetBytes(body, "generationConfig")
	cfg := generation.Get("imageConfig")
	plan := GeminiImagePlan{Size: strings.TrimSpace(cfg.Get("imageSize").String()), Units: 1}
	if profile == nil {
		return plan, nil
	}
	plan.Size = strings.ToUpper(plan.Size)
	if format := gjson.GetBytes(body, "response_format"); format.Exists() && format.Str != "url" && format.Str != "b64_json" {
		return plan, errors.New("response_format must be url or b64_json")
	}
	if ratio := cfg.Get("aspectRatio").String(); ratio != "" && !slices.Contains(profile.AspectRatios, ratio) {
		return plan, fmt.Errorf("unsupported aspect_ratio %q", ratio)
	}
	layer := cfg.Get("layer")
	if !layer.Exists() {
		layer = generation.Get("layer")
	}
	if !layer.Exists() {
		layer = gjson.GetBytes(body, "layer")
	}
	if layer.Exists() && layer.Type != gjson.True && layer.Type != gjson.False {
		return plan, errors.New("layer must be a boolean")
	}
	plan.Layer = layer.Bool()
	if plan.Layer {
		if profile.MaxLayers == 0 {
			return plan, errors.New("this model does not support the layer field")
		}
		plan.Units = min(4, profile.MaxLayers)
	}
	count := cfg.Get("layer_max_count")
	if other := cfg.Get("layerMaxCount"); other.Exists() && count.Exists() && other.Raw != count.Raw {
		return plan, errors.New("conflicting layer counts")
	} else if !count.Exists() {
		count = other
	}
	if count.Exists() {
		if !plan.Layer || count.Type != gjson.Number || count.Num < 2 || count.Num != float64(count.Int()) {
			return plan, errors.New("layer_max_count requires layer=true and an integer of at least 2")
		}
		plan.Units = min(int(count.Int()), profile.MaxLayers)
	}
	if task := cfg.Get("task"); task.Exists() {
		if task.Str != GeminiSVGLayering || !profile.SVGLayering || plan.Layer {
			return plan, errors.New("SVG_LAYERING requires a supported model and cannot be combined with layer")
		}
		plan.SVG, plan.Units = true, 2
		if plan.Size == "" {
			plan.Size = ImageBillingSize1K
		}
	}

	if len(profile.Resolutions) == 1 {
		plan.Size = profile.DefaultSize()
	}
	if plan.Size != "" && (!profile.SupportsSize(plan.Size) || (plan.SVG && plan.Size == ImageBillingSize8K)) {
		return plan, fmt.Errorf("unsupported imageSize %q for this operation", plan.Size)
	}
	messages := gjson.GetBytes(body, "contents").Array()
	if plan.SVG && (len(messages) != 1 || (messages[0].Get("role").Exists() && messages[0].Get("role").String() != "user")) {
		return plan, errors.New("SVG_LAYERING requires one user message")
	}
	refs := 0
	marked := map[string]gjson.Result{}
	markedMessage := -1
	for index, message := range messages {
		for _, part := range message.Get("parts").Array() {
			if part.Get("inlineData").Exists() || part.Get("fileData").Exists() {
				refs++
			}
			kind := part.Get("imageMetadata.referenceType").Str
			if kind != "BASE_IMAGE" && kind != "MASK" {
				continue
			}
			if !profile.MaskEditing || plan.SVG || plan.Layer || marked[kind].Exists() || (markedMessage >= 0 && markedMessage != index) {
				return plan, errors.New("mask editing requires one BASE_IMAGE and one MASK in the same message, without layering")
			}
			markedMessage, marked[kind] = index, part
		}
	}
	if plan.SVG && refs > 1 {
		return plan, errors.New("SVG_LAYERING accepts at most one reference image")
	}
	if len(marked) > 0 {
		if plan.Size == ImageBillingSize8K {
			return plan, errors.New("unsupported imageSize 8K for mask editing")
		}
		if len(marked) != 2 || refs != 2 {
			return plan, errors.New("mask editing requires exactly one BASE_IMAGE and one MASK")
		}
		plan.Mask = true
		base, err := geminiMaskImageConfig(marked["BASE_IMAGE"], false)
		if err != nil {
			return plan, err
		}
		mask, err := geminiMaskImageConfig(marked["MASK"], true)
		if err != nil {
			return plan, err
		}
		if int64(base.Width)*int64(mask.Height) != int64(base.Height)*int64(mask.Width) {
			return plan, errors.New("mask and base image must have the same aspect ratio")
		}
		if plan.Size == "" {
			plan.Size = NormalizeImageBillingTierOrDefault(fmt.Sprintf("%dx%d", base.Width, base.Height))
		}
	}
	if plan.Size == "" {
		plan.Size = profile.DefaultSize()
	}
	return plan, nil
}

func geminiMaskImageConfig(part gjson.Result, mask bool) (image.Config, error) {
	inline := part.Get("inlineData")
	data := inline.Get("data").Str
	mimeType := inline.Get("mimeType").Str
	if data == "" || part.Get("fileData").Exists() || (mimeType != "image/png" && mimeType != "image/jpeg" && mimeType != "image/webp") {
		return image.Config{}, errors.New("mask editing requires inlineData in PNG, JPEG or WebP format")
	}
	cfg, format, err := image.DecodeConfig(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil || "image/"+format != mimeType || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 20_000_000/cfg.Height {
		return image.Config{}, errors.New("invalid mask or base image, maximum 20 million pixels per image")
	}
	if mask {
		img, _, err := image.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		if err != nil {
			return image.Config{}, errors.New("invalid mask image")
		}
		for y := 0; y < cfg.Height; y++ {
			for x := 0; x < cfg.Width; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if r+g+b > 0 {
					return cfg, nil
				}
			}
		}
		return image.Config{}, errors.New("mask must contain a white edit region")
	}
	return cfg, nil
}
