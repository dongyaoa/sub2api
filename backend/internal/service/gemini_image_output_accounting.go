package service

import (
	"strings"

	"github.com/cespare/xxhash/v2"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// geminiImageOutputCounterKey 是请求级图片计数器挂在 gin.Context 上的键。
const geminiImageOutputCounterKey = "gemini_image_output_counter"

// Keep the largest multiplicity of each image across SSE events. This handles
// incremental and cumulative streams without retaining large image payloads.
type geminiImageOutputCounter struct {
	count      int
	svg        bool
	blocked    bool
	seen       map[geminiAssetKey]int
	candidates map[int]*geminiImageTotals
}

type geminiAssetKey struct {
	candidate int
	hash      uint64
	svg       bool
}

type geminiImageTotals struct {
	raster, svg int
}

// Keep raster previews and SVG files as separate assets for delivery, but
// charge the larger count per candidate, even if they arrive in separate SSE events.
func (counter *geminiImageOutputCounter) observe(payload []byte) {
	// An explicit safety refusal is not an image even for a known image model.
	if !counter.blocked && (gjson.GetBytes(payload, "promptFeedback.blockReason").String() != "" ||
		gjson.GetBytes(payload, "response.promptFeedback.blockReason").String() != "") {
		counter.blocked = true
	}
	var inEvent map[geminiAssetKey]int
	visitGeminiImageParts(payload, func(candidate int, item GeminiImageOutput) {
		if counter.seen == nil {
			counter.seen = make(map[geminiAssetKey]int)
			counter.candidates = make(map[int]*geminiImageTotals)
		}
		if inEvent == nil {
			inEvent = make(map[geminiAssetKey]int)
		}
		key := geminiAssetKey{candidate, xxhash.Sum64String(item.Data + item.URL), item.MimeType == "image/svg+xml"}
		inEvent[key]++
		if inEvent[key] <= counter.seen[key] {
			return
		}
		counter.seen[key] = inEvent[key]
		totals := counter.candidates[candidate]
		if totals == nil {
			totals = &geminiImageTotals{}
			counter.candidates[candidate] = totals
		}
		before := max(totals.raster, totals.svg)
		if key.svg {
			totals.svg++
			counter.svg = true
		} else {
			totals.raster++
		}
		counter.count += max(totals.raster, totals.svg) - before
	})
}

// beginGeminiImageOutputObservation 在每次 Forward 开头重置计数器。
// failover 会拿同一个 gin.Context 重跑转发，不重置就会把上一个账号的图数带进来。
func beginGeminiImageOutputObservation(c *gin.Context) *geminiImageOutputCounter {
	if c == nil {
		return nil
	}
	counter := &geminiImageOutputCounter{}
	c.Set(geminiImageOutputCounterKey, counter)
	return counter
}

func geminiImageOutputCounterFromContext(c *gin.Context) *geminiImageOutputCounter {
	if c == nil {
		return nil
	}
	value, ok := c.Get(geminiImageOutputCounterKey)
	if !ok {
		return nil
	}
	counter, _ := value.(*geminiImageOutputCounter)
	return counter
}

// observeGeminiImageOutputs 观测一段上游响应（整份或单个 chunk）里的图片。
// 调用点与 upstreamResponseModelObserver.ObserveGemini 一一对应——那里拿得到
// 解包后的上游响应体，这里需要的是同一份字节。
func observeGeminiImageOutputs(c *gin.Context, payload []byte) {
	counter := geminiImageOutputCounterFromContext(c)
	if counter == nil {
		return
	}
	counter.observe(payload)
}

func observedGeminiImageOutputs(c *gin.Context) int {
	counter := geminiImageOutputCounterFromContext(c)
	if counter == nil {
		return 0
	}
	return counter.count
}

// resolveGeminiImageCount 决定本次请求按几张图计费。
//
// 优先用上游真正返回的图片数：走 GeminiMessagesCompatService 的账号多是
// API Key + 自定义模型映射，客户端请求名和上游模型名都可能是站长自取的别名
// （issue #5358 里的 nana-banana-2），isImageGenerationModel 的白名单必然判不出，
// 于是 ImageCount=0，calculateRecordUsageCost 整条按次计费分支不触发，
// 生图请求全部记 $0。
//
// 只有响应里数不出图时（例如聚合函数丢掉了图片 part）才退回既有的模型名
// 启发式，保证老行为不回退；这里额外也认映射后的上游模型名，与 shouldSkipCodexPlanGatedImageModelCooldown 对
// requestedModel / modelKey 双取的口径一致。
func resolveGeminiImageCount(c *gin.Context, originalModel, mappedModel string) int {
	if counter := geminiImageOutputCounterFromContext(c); counter != nil && (counter.count > 0 || counter.blocked) {
		return counter.count
	}
	if isImageGenerationModel(originalModel) || isImageGenerationModel(mappedModel) {
		return 1
	}
	return 0
}

func countGeminiImageOutputs(payload []byte) int {
	var counter geminiImageOutputCounter
	counter.observe(payload)
	return counter.count
}

type GeminiImageOutput struct {
	MimeType string
	Data     string
	URL      string
	Text     string
}

// VisitGeminiImageOutputs keeps native response order. URL adapters may also
// return Markdown for the same image. Only structured parts are assets.
func VisitGeminiImageOutputs(payload []byte, visit func(GeminiImageOutput)) {
	visitGeminiImageParts(payload, func(_ int, item GeminiImageOutput) { visit(item) })
}

func visitGeminiImageParts(payload []byte, visit func(int, GeminiImageOutput)) {
	if !gjson.ValidBytes(payload) {
		return
	}
	root := gjson.ParseBytes(payload)
	if nested := root.Get("response"); nested.IsObject() {
		root = nested
	}
	root.Get("candidates").ForEach(func(index, candidate gjson.Result) bool {
		id := int(index.Int())
		if explicit := candidate.Get("index"); explicit.Type == gjson.Number {
			id = int(explicit.Int())
		}
		var text strings.Builder
		candidate.Get("content.parts").ForEach(func(_, part gjson.Result) bool {
			if part.Get("thought").Bool() {
				return true
			}
			if value := part.Get("text").Str; value != "" && !strings.HasPrefix(strings.TrimSpace(value), "![") && text.Len()+len(value) <= 16384 {
				_, _ = text.WriteString(value)
			}
			if item, ok := geminiImagePart(part); ok {
				item.Text = strings.TrimSpace(text.String())
				visit(id, item)
			}
			return true
		})
		return true
	})
}

func geminiImagePart(part gjson.Result) (GeminiImageOutput, bool) {
	for _, key := range []string{"inlineData", "inline_data", "fileData", "file_data"} {
		partData := part.Get(key)
		if !partData.IsObject() {
			continue
		}
		mimeType := partData.Get("mimeType").Str
		if mimeType == "" {
			mimeType = partData.Get("mime_type").Str
		}
		item := GeminiImageOutput{MimeType: strings.ToLower(strings.TrimSpace(mimeType))}
		if geminiImageKindForMIME(item.MimeType) == geminiImagePartNone {
			continue
		}
		if key == "fileData" || key == "file_data" {
			item.URL = strings.TrimSpace(partData.Get("fileUri").Str)
			if item.URL == "" {
				item.URL = strings.TrimSpace(partData.Get("file_uri").Str)
			}
		} else {
			item.Data = strings.TrimSpace(partData.Get("data").Str)
		}
		if item.Data != "" || item.URL != "" {
			return item, true
		}
	}
	return GeminiImageOutput{}, false
}

type geminiImagePartKind uint8

const (
	geminiImagePartNone geminiImagePartKind = iota
	geminiImagePartRaster
	geminiImagePartSVG
)

func geminiImageKindForMIME(mimeType string) geminiImagePartKind {
	if isGeminiInlineImageMIMEType(mimeType) {
		return geminiImagePartRaster
	}
	if mimeType == "image/svg+xml" {
		return geminiImagePartSVG
	}
	return geminiImagePartNone
}
