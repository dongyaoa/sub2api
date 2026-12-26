package service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const (
	OpenAIEndpointCapabilityHaojiVideo  OpenAIEndpointCapability = "haoji_video"
	OpenAIEndpointCapabilityAcrossVideo OpenAIEndpointCapability = "across_video"
	haojiVideoProvider                                           = "haoji"
	acrossVideoProvider                                          = "across"
	referencePricePrefix                                         = "reference-"
)

func ProviderVideoEndpoint(model string) OpenAIEndpointCapability {
	if _, ok := haojiVideoSpecs[model]; ok {
		return OpenAIEndpointCapabilityHaojiVideo
	}
	if _, ok := acrossVideoSpecs[model]; ok {
		return OpenAIEndpointCapabilityAcrossVideo
	}
	return ""
}

func videoTaskTariff(endpoint OpenAIEndpointCapability, model string) (BillingMode, []string) {
	switch endpoint {
	case OpenAIEndpointCapabilityHaojiVideo:
		spec := haojiVideoSpecs[model]
		if spec.billingMode == BillingModePerRequest {
			labels := append([]string(nil), spec.resolutions...)
			for _, label := range spec.resolutions {
				labels = append(labels, referencePricePrefix+label)
			}
			return BillingModePerRequest, labels
		}
		return spec.billingMode, spec.resolutions
	case OpenAIEndpointCapabilityAcrossVideo:
		return BillingModeVideo, acrossVideoSpecs[model].resolutions
	case OpenAIEndpointCapabilityYY2OfficialVideo:
		return BillingModeVideo, YYVideoResolutions(model)
	case OpenAIEndpointCapabilityYY2CommonVideo:
		return BillingModePerRequest, yyCommonPricingLabels(model)
	}
	return "", nil
}

// Parse the selected protocol once. Moderation, pricing and the persisted
// upstream request must all see the same model, duration and media.
func ParseProviderVideoRequest(endpoint OpenAIEndpointCapability, model, contentType string, body []byte) (GrokMediaRequestInfo, []byte, error) {
	var info GrokMediaRequestInfo
	var payload []byte
	var err error
	if ProviderVideoEndpoint(model) != endpoint {
		return info, nil, errors.New("video model does not match the selected protocol")
	}
	switch endpoint {
	case OpenAIEndpointCapabilityHaojiVideo:
		payload, err = NormalizeHaojiVideoRequest(contentType, body)
	case OpenAIEndpointCapabilityAcrossVideo:
		payload, err = NormalizeAcrossVideoRequest(contentType, body)
	default:
		return info, nil, errors.New("unsupported video protocol")
	}
	if err != nil {
		return info, nil, err
	}
	data := gjson.ParseBytes(payload)
	if data.Get("model").String() != model {
		return info, nil, errors.New("inconsistent video model")
	}
	info = GrokMediaRequestInfo{Model: model, Prompt: data.Get("prompt").String(), N: 1, AspectRatio: data.Get("aspect_ratio").String()}
	var seconds string
	if endpoint == OpenAIEndpointCapabilityHaojiVideo {
		seconds, info.Size, info.Resolution = haojiVideoDimensions(payload)
		_, info.AspectRatio = haojiSizeInfo(info.Size)
	} else {
		seconds, info.Size, info.Resolution = acrossVideoDimensions(payload)
	}
	info.DurationSeconds, _ = strconv.Atoi(seconds)
	for _, field := range []string{"first_frame.image_url", "last_frame.image_url", "image_url", "last_frame_url"} {
		if u := data.Get(field).String(); u != "" {
			info.InputImageURLs = append(info.InputImageURLs, u)
		}
	}
	for _, kind := range []string{"image", "video"} {
		for _, item := range data.Get("reference_" + kind + "s").Array() {
			if item.IsObject() {
				item = item.Get(kind + "_url")
			}
			if kind == "image" {
				info.InputImageURLs = append(info.InputImageURLs, item.String())
			} else {
				info.InputVideoURLs = append(info.InputVideoURLs, item.String())
			}
		}
	}
	return info, payload, nil
}

func VideoClientRequestID(model string, body []byte) string {
	if ProviderVideoEndpoint(model) != OpenAIEndpointCapabilityHaojiVideo {
		return ""
	}
	id := gjson.GetBytes(body, "metadata.client_request_id")
	if id.Type != gjson.String || strings.ContainsAny(id.String(), "\r\n") {
		return ""
	}
	// A valid 200-character business ID may be larger than the HTTP
	// idempotency header's 256-byte budget (e.g. CJK). Keep it local.
	value := strings.TrimSpace(id.String())
	if len(value) > 256 {
		return "video-metadata-" + seedanceHash([]byte(value))
	}
	return value
}

type previewBindingKey struct{}

func VideoPreviewID(payload []byte) string {
	return gjson.GetBytes(payload, "draft_task_id").String()
}

// The caller looks up the preview with GetOwned. The local ID stays in the
// idempotency fingerprint. Only the worker payload contains the provider ID.
func BindVideoPreview(ctx context.Context, task *SeedanceQueueTask, payload []byte) (context.Context, int, error) {
	if task == nil || task.AccountID <= 0 || task.Provider != acrossVideoProvider || task.ID != VideoPreviewID(payload) ||
		task.Model != "kling-4.5" || task.Resolution != "480p" || task.State != "completed" || task.CompletedAt == nil ||
		time.Since(*task.CompletedAt) > 14*24*time.Hour || task.UpstreamID == "" {
		return ctx, 0, errors.New("draft_task_id requires a completed 480p Kling preview from the last 14 days")
	}
	seconds, err := strconv.Atoi(task.Seconds)
	given := gjson.GetBytes(payload, "seconds")
	if err != nil || seconds < 3 || seconds > 45 || (given.Exists() && given.Int() != int64(seconds)) {
		return ctx, 0, errors.New("seconds must match the original preview")
	}
	return context.WithValue(ctx, previewBindingKey{}, task), seconds, nil
}

func upstreamPreviewPayload(ctx context.Context, accountID int64, payload []byte) ([]byte, error) {
	preview, ok := ctx.Value(previewBindingKey{}).(*SeedanceQueueTask)
	if !ok || preview.AccountID != accountID || preview.ID != VideoPreviewID(payload) {
		return nil, ErrSeedanceQueueTaskNotFound
	}
	data, err := sjson.SetBytes(payload, "draft_task_id", preview.UpstreamID)
	if err != nil {
		return nil, err
	}
	seconds, err := strconv.Atoi(preview.Seconds)
	if err != nil {
		return nil, err
	}
	return sjson.SetBytes(data, "seconds", seconds)
}
