package service

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// normalizeGeminiImageRequestBody converts the responseFormat.image shape
// emitted by canvas.best into Gemini's native generationConfig.imageConfig
// shape. The conversion is intentionally body-driven so it also works when a
// channel maps a custom model alias to a Gemini image model.
func normalizeGeminiImageRequestBody(body []byte) ([]byte, bool, error) {
	// Native clients normally already use the correct shape. Avoid decoding
	// every inline reference just to check for a compatibility field.
	if !bytes.Contains(body, []byte(`"responseFormat"`)) && !bytes.Contains(body, []byte(`"response_format"`)) {
		return body, false, nil
	}
	if !gjson.GetBytes(body, "generationConfig.responseFormat.image").IsObject() && !gjson.GetBytes(body, "generationConfig.response_format.image").IsObject() {
		return body, false, nil
	}
	var root map[string]any
	if err := json.Unmarshal(body, &root); err != nil {
		return body, false, nil
	}

	generationConfig, ok := root["generationConfig"].(map[string]any)
	if !ok {
		return body, false, nil
	}
	responseFormat, ok := firstObject(generationConfig, "responseFormat", "response_format")
	if !ok {
		return body, false, nil
	}
	imageConfig, ok := firstObject(responseFormat, "image")
	if !ok {
		return body, false, nil
	}

	standardImageConfig, ok := firstObject(generationConfig, "imageConfig")
	if !ok {
		if legacyImageConfig, legacyOK := firstObject(generationConfig, "image_config"); legacyOK {
			standardImageConfig = legacyImageConfig
			generationConfig["imageConfig"] = standardImageConfig
			delete(generationConfig, "image_config")
		} else {
			standardImageConfig = make(map[string]any)
			generationConfig["imageConfig"] = standardImageConfig
		}
	}
	copyGeminiImageConfigField(standardImageConfig, imageConfig, "aspectRatio", "aspect_ratio")
	copyGeminiImageConfigField(standardImageConfig, imageConfig, "imageSize", "image_size")
	copyGeminiImageConfigField(standardImageConfig, imageConfig, "layer")
	copyGeminiImageConfigField(standardImageConfig, imageConfig, "layer_max_count", "layerMaxCount")
	copyGeminiImageConfigField(standardImageConfig, imageConfig, "task")

	delete(generationConfig, "responseFormat")
	delete(generationConfig, "response_format")
	if value, ok := standardImageConfig["imageSize"].(string); ok {
		standardImageConfig["imageSize"] = strings.ToUpper(strings.TrimSpace(value))
	}

	normalized, err := json.Marshal(root)
	if err != nil {
		return body, false, err
	}
	return normalized, true, nil
}

// Apply the same resolution and layer cap used by admission before sending the
// request. Preserve omitted defaults, especially automatic mask resolution.
func normalizeGeminiImageOptions(body []byte, plan GeminiImagePlan) ([]byte, error) {
	const prefix = "generationConfig.imageConfig."
	cfg := gjson.GetBytes(body, "generationConfig.imageConfig")
	if size := cfg.Get("imageSize"); size.Exists() && size.Str != plan.Size {
		updated, err := sjson.SetBytes(body, prefix+"imageSize", plan.Size)
		if err != nil {
			return nil, err
		}
		body = updated
	}
	if plan.Layer {
		for _, key := range []string{"layer_max_count", "layerMaxCount"} {
			if n := cfg.Get(key); n.Exists() && n.Int() > int64(plan.Units) {
				updated, err := sjson.SetBytes(body, prefix+key, plan.Units)
				if err != nil {
					return nil, err
				}
				body = updated
			}
		}
	}
	return body, nil
}

func firstObject(parent map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if value, ok := parent[key].(map[string]any); ok {
			return value, true
		}
	}
	return nil, false
}

func copyGeminiImageConfigField(dst, src map[string]any, canonical string, aliases ...string) {
	if value, exists := dst[canonical]; exists && !isEmptyGeminiImageConfigValue(value) {
		return
	}
	for _, key := range append([]string{canonical}, aliases...) {
		if value, exists := src[key]; exists && !isEmptyGeminiImageConfigValue(value) {
			dst[canonical] = value
			return
		}
	}
}

func isEmptyGeminiImageConfigValue(value any) bool {
	if value == nil {
		return true
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) == ""
	}
	return false
}
