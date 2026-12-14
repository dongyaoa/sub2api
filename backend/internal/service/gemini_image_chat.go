package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/tidwall/gjson"
)

// GeminiImageFileData passes a public reference to a compatible provider. It
// does not download the URL on the gateway or attach any gateway credentials.
func GeminiImageFileData(value string) (map[string]string, error) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("reference image must be an HTTP(S) URL")
	}
	mimeType := "image/jpeg"
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".png":
		mimeType = "image/png"
	case ".webp":
		mimeType = "image/webp"
	}
	return map[string]string{"mimeType": mimeType, "fileUri": u.String()}, nil
}

// The general Chat -> Responses -> Claude bridge only accepts data URIs.
// Keep URL references in their original turns for compatible image models.
func geminiImageChatRequest(req *apicompat.ChatCompletionsRequest, raw []byte) ([]byte, error) {
	for _, key := range []string{"size", "imageSize", "resolution"} {
		if strings.EqualFold(strings.TrimSpace(gjson.GetBytes(raw, key).Str), ImageBillingSize8K) {
			return nil, errors.New("select the 8K model name for Chat, or use imageSize in the Gemini native API")
		}
	}
	for _, key := range []string{"task", "layer", "layer_max_count", "layerMaxCount", "mask", "imageConfig", "generationConfig.imageConfig"} {
		if gjson.GetBytes(raw, key).Exists() {
			return nil, errors.New("use the Gemini native API for image options, layers or mask edits")
		}
	}
	contents := make([]any, 0, len(req.Messages))
	hasUser := false
	var instructions []any
	count := 0
	for _, msg := range req.Messages {
		parts := make([]any, 0, 2)
		content := gjson.ParseBytes(msg.Content)
		if content.Type == gjson.String {
			parts = append(parts, map[string]string{"text": content.Str})
		} else {
			for _, part := range content.Array() {
				switch part.Get("type").Str {
				case "text":
					parts = append(parts, map[string]string{"text": part.Get("text").Str})
				case "image_url":
					count++
					if count > 16 {
						return nil, errors.New("image chat accepts up to 16 references")
					}
					value := part.Get("image_url.url").Str
					if strings.HasPrefix(value, "data:") {
						header, data, ok := strings.Cut(value[5:], ";base64,")
						if !ok || !isGeminiInlineImageMIMEType(header) || !isValidBase64(data) {
							return nil, errors.New("invalid image data URL")
						}
						parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": header, "data": data}})
					} else {
						file, err := GeminiImageFileData(value)
						if err != nil {
							return nil, err
						}
						parts = append(parts, map[string]any{"fileData": file})
					}
				default:
					return nil, errors.New("image chat supports text and image_url parts")
				}
			}
		}
		role := msg.Role
		switch role {
		case "system", "developer":
			instructions = append(instructions, parts...)
			continue
		case "assistant":
			role = "model"
		case "user":
			hasUser = true
		default:
			return nil, errors.New("unsupported role in image chat")
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	if !hasUser {
		return nil, errors.New("image chat requires a user message")
	}
	body := map[string]any{"contents": contents, "generationConfig": map[string]any{"responseModalities": []string{"IMAGE"}}}
	if len(instructions) > 0 {
		body["systemInstruction"] = map[string]any{"parts": instructions}
	}
	return json.Marshal(body)
}

// Some providers send both fileData and an identical Markdown part.
func renderGeminiChatImages(response map[string]any, stream bool) {
	parts := extractGeminiParts(response)
	for _, part := range parts {
		if file, ok := part["fileData"].(map[string]any); ok {
			link, _ := file["fileUri"].(string)
			mimeType, _ := file["mimeType"].(string)
			if !isGeminiInlineImageMIMEType(mimeType) || (!strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://")) {
				continue
			}
			duplicate := false
			for _, other := range parts {
				if text, _ := other["text"].(string); strings.Contains(text, link) {
					duplicate = true
					break
				}
			}
			if !duplicate {
				part["text"] = "![image](" + link + ")"
			}
		} else if inline, ok := part["inlineData"].(map[string]any); stream && ok {
			mimeType, _ := inline["mimeType"].(string)
			data, _ := inline["data"].(string)
			if isGeminiInlineImageMIMEType(mimeType) && isValidBase64(data) {
				part["text"] = "![image](data:" + mimeType + ";base64," + data + ")"
			}
		}
	}
}
