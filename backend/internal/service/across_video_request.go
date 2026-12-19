package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
)

// These are API IDs. Kling 4.5 Preview is distinct from the per-video and
// multi-image editions. The case of happywanJM is significant.
var acrossVideoSpecs = map[string]videoModelSpec{
	"kling-4.5":      {[]string{"480p", "1080p"}, "480p", 3, 45, 5, 0, 0, 0},
	"happywanJM":     {[]string{"480p", "720p", "1080p"}, "720p", 4, 45, 5, 50, 10, 10},
	"minimax-h3":     {[]string{"768p", "480p", "1088p", "1440p", "1536p"}, "768p", 3, 15, 5, 9, 0, 3},
	"minimax-h3-30s": {[]string{"768p", "480p", "1088p", "1440p", "1536p"}, "768p", 3, 30, 5, 9, 0, 3},
	"muse-video-2":   {[]string{"720p"}, "720p", 5, 30, 5, 10, 5, 5},
}

func acrossVideoDimensions(payload []byte) (seconds, size, resolution string) {
	obj := gjson.ParseBytes(payload)
	resolution = obj.Get("resolution").String()
	return obj.Get("seconds").String(), videoPixelSize(resolution, obj.Get("aspect_ratio").String()), resolution
}

// NormalizeAcrossVideoRequest builds a native /v1/videos payload. In particular
// the two MiniMax IDs use URL arrays, not the legacy video.v1 media_inputs.
func NormalizeAcrossVideoRequest(contentType string, body []byte) ([]byte, error) {
	fields, err := videoRequestFields(contentType, body)
	if err != nil {
		return nil, err
	}
	// The router uses the first JSON value for a key, whereas json.Unmarshal
	// keeps the last. Never let a duplicate change the model or billing tier.
	if obj := gjson.ParseBytes(body); obj.IsObject() {
		count := 0
		obj.ForEach(func(_, _ gjson.Result) bool {
			count++
			return true
		})
		if count != len(fields) {
			return nil, errors.New("duplicate video request field")
		}
	}
	model, err := seedanceQueueString("model", fields["model"])
	spec, ok := acrossVideoSpecs[model]
	if err != nil || !ok {
		return nil, errors.New("unsupported video model")
	}
	seconds, hasSeconds, err := seedanceQueueAliases(fields, yyVideoAliasedSeconds, "seconds", "duration", "duration_seconds")
	if err != nil {
		return nil, err
	}
	if !hasSeconds {
		seconds = spec.defaultDuration
	}
	if seconds < spec.minDuration || seconds > spec.maxDuration {
		return nil, fmt.Errorf("%s requires %d–%d seconds", model, spec.minDuration, spec.maxDuration)
	}
	res, hasRes, err := seedanceQueueAliases(fields, seedanceQueueString, "resolution")
	if err != nil {
		return nil, err
	}
	res = strings.ToLower(strings.TrimSpace(res))
	if !hasRes {
		res = spec.defaultResolution
	}
	if !slices.Contains(spec.resolutions, res) {
		return nil, fmt.Errorf("%s resolution must be one of %s", model, strings.Join(spec.resolutions, ", "))
	}
	fields["resolution"], _ = json.Marshal(res)
	_, upgrade := fields["draft_task_id"]
	if hasSeconds || !upgrade {
		fields["seconds"], _ = json.Marshal(seconds)
	}
	if upgrade {
		// Leave the local ID and missing duration intact. The caller must
		// authorize the original preview and bind its account and duration.
		id, err := seedanceQueueString("draft_task_id", fields["draft_task_id"])
		if err != nil || !isSafeUpstreamPathSegment(id) || model != "kling-4.5" || res != "1080p" {
			return nil, errors.New("draft_task_id requires a valid kling-4.5 preview ID and 1080p")
		}
		if len(fields) != 3 && !(len(fields) == 4 && hasSeconds) {
			return nil, errors.New("a preview upgrade accepts only model, draft_task_id, resolution and optional seconds")
		}
		return json.Marshal(fields)
	}
	if err := validateAcrossVideoInputs(model, spec, fields); err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

func validateAcrossVideoInputs(model string, spec videoModelSpec, fields map[string]json.RawMessage) error {
	prompt, err := seedanceQueueString("prompt", fields["prompt"])
	if err != nil {
		return err
	}
	ratio, present, err := seedanceQueueAliases(fields, seedanceQueueString, "aspect_ratio")
	if err != nil {
		return err
	}
	if !present {
		ratio = "16:9"
		if model == "kling-4.5" && fields["image_url"] != nil {
			ratio = "auto"
		}
	}
	ratios := []string{"16:9", "9:16"}
	maxPrompt, maxRefs := 5000, spec.maxImages+spec.maxVideos+spec.maxAudios
	switch model {
	case "kling-4.5":
		ratios = append(ratios, "1:1", "3:4", "4:3", "21:9", "auto")
		maxPrompt = 16000
		if fields["last_frame_url"] != nil && fields["image_url"] == nil {
			return errors.New("last_frame_url requires image_url")
		}
	case "happywanJM":
		ratios = append(ratios, "1:1", "3:4", "4:3", "21:9")
		maxRefs = 50
	case "muse-video-2":
		maxRefs, maxPrompt = 10, 4000
	case "minimax-h3", "minimax-h3-30s":
		if fields["with_sound"] == nil {
			fields["with_sound"] = json.RawMessage("true")
		}
	}
	if utf8.RuneCountInString(prompt) > maxPrompt {
		return fmt.Errorf("%s prompt exceeds %d characters", model, maxPrompt)
	}
	if !slices.Contains(ratios, ratio) {
		return fmt.Errorf("%s aspect_ratio must be one of %s", model, strings.Join(ratios, ", "))
	}
	fields["aspect_ratio"], _ = json.Marshal(ratio)
	total := 0
	for key, raw := range fields {
		switch key {
		case "model", "prompt", "seconds", "resolution", "aspect_ratio":
		case "with_sound":
			if (model != "minimax-h3" && model != "minimax-h3-30s") || (string(raw) != "true" && string(raw) != "false") {
				return errors.New("with_sound must be a boolean and is only supported by MiniMax H3")
			}
		case "image_url", "last_frame_url":
			frame, err := seedanceQueueString(key, raw)
			if model != "kling-4.5" || err != nil || !validAcrossReference(model, key, frame) {
				return errors.New("only kling-4.5 accepts frames, each a public HTTPS JPG or PNG URL")
			}
		case "reference_images", "reference_videos", "reference_audios":
			limit := spec.maxImages
			if key == "reference_videos" {
				limit = spec.maxVideos
			} else if key == "reference_audios" {
				limit = spec.maxAudios
			}
			if limit == 0 {
				return fmt.Errorf("%s does not support %s", model, key)
			}
			var refs []string
			if json.Unmarshal(raw, &refs) != nil || refs == nil || len(refs) > limit {
				return fmt.Errorf("%s must be an array of at most %d URLs", key, limit)
			}
			total += len(refs)
			for _, ref := range refs {
				if !validAcrossReference(model, key, ref) {
					return fmt.Errorf("invalid %s entry, use a public HTTPS media URL", key)
				}
			}
		default:
			return fmt.Errorf("unsupported video request field for %s", model)
		}
	}
	if total > maxRefs {
		return fmt.Errorf("%s accepts at most %d references in total", model, maxRefs)
	}
	return nil
}

func validAcrossReference(model, field, ref string) bool {
	if (model == "minimax-h3" || model == "minimax-h3-30s") && strings.HasPrefix(ref, "data:") {
		kind, data, ok := strings.Cut(ref, ";base64,")
		if !ok || data == "" {
			return false
		}
		switch kind {
		case "data:image/jpeg", "data:image/png", "data:image/webp":
			if field != "reference_images" {
				return false
			}
		case "data:audio/mp3", "data:audio/mpeg", "data:audio/wav", "data:audio/x-wav":
			if field != "reference_audios" {
				return false
			}
		default:
			return false
		}
		n, err := io.Copy(io.Discard, base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
		return err == nil && n > 0
	}
	u, err := url.ParseRequestURI(ref)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" ||
		urlvalidator.IsBlockedHost(u.Hostname()) || strings.ContainsAny(ref, " #\\\t\r\n") {
		return false
	}
	if model == "kling-4.5" || model == "muse-video-2" {
		if len(ref) > 8192 || (u.Port() != "" && u.Port() != "443") || !strings.Contains(u.Hostname(), ".") || strings.HasSuffix(strings.ToLower(u.Hostname()), ".invalid") {
			return false
		}
	}
	return model != "kling-4.5" || !strings.HasSuffix(strings.ToLower(u.Path), ".webp")
}
