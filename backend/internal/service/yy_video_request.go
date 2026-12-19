package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

type videoModelSpec struct {
	resolutions                               []string
	defaultResolution                         string
	minDuration, maxDuration, defaultDuration int
	maxImages, maxVideos, maxAudios           int
}

var yyVideoSpecs = map[string]videoModelSpec{
	"seedance-2.0":       {[]string{"480p", "720p"}, "720p", 5, 15, 5, 9, 3, 3},
	"seedance-2.0-fast":  {[]string{"480p", "720p"}, "720p", 5, 15, 5, 9, 3, 3},
	"seedance-2.5":       {[]string{"480p", "720p", "1080p"}, "720p", 4, 30, 4, 30, 10, 10},
	"seedance-2.5-flash": {[]string{"480p", "720p"}, "480p", 4, 30, 4, 10, 5, 5},
	"minimax-h3":         {[]string{"768p", "2k"}, "768p", 4, 15, 4, 9, 3, 3},
	"kling-v4.0":         {[]string{"720p", "1080p"}, "720p", 4, 30, 4, 10, 5, 3},
}

func IsYYVideoModel(model string) bool {
	_, ok := yyVideoSpecs[model]
	return ok
}

func YYVideoResolutions(model string) []string {
	return slices.Clone(yyVideoSpecs[model].resolutions)
}

func yyVideoPixelTier(shortEdge int) string {
	switch shortEdge {
	case 480, 720, 768, 1080:
		return strconv.Itoa(shortEdge) + "p"
	case 1440:
		return "2k"
	}
	return ""
}

func videoPixelSize(tier, ratio string) string {
	height, err := strconv.Atoi(strings.TrimSuffix(strings.ToLower(tier), "p"))
	if tier == "2k" {
		height, err = 1440, nil
	}
	if err != nil || height <= 0 {
		return ""
	}
	a, b, ok := strings.Cut(ratio, ":")
	if !ok {
		return ""
	}
	w, e1 := strconv.Atoi(a)
	h, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil || w <= 0 || h <= 0 || w > 100 || h > 100 {
		return ""
	}
	// A ratio with no integral dimensions at the requested tier may be rounded
	// by the provider. Do not claim an exact pixel size in that case.
	short := min(w, h)
	if height*max(w, h)%short != 0 {
		return ""
	}
	return fmt.Sprintf("%dx%d", height*w/short, height*h/short)
}

func YYVideoDimensions(payload []byte) (seconds, size string) {
	return gjson.GetBytes(payload, "duration_seconds").String(), videoPixelSize(strings.ToLower(gjson.GetBytes(payload, "resolution").String()), gjson.GetBytes(payload, "aspect_ratio").String())
}

// YY documents JSON video.v1. Accept the OpenAI SDK's multipart form too.
// Bracket-shaped array/object fields are expanded only on the multipart path.
func videoRequestFields(contentType string, body []byte) (map[string]json.RawMessage, error) {
	mediaType := "application/json"
	var params map[string]string
	var err error
	if contentType != "" {
		mediaType, params, err = mime.ParseMediaType(contentType)
	}
	if err != nil {
		return nil, errors.New("invalid Content-Type")
	}
	var fields map[string]json.RawMessage
	if mediaType == "application/json" {
		if !utf8.Valid(body) || json.Unmarshal(body, &fields) != nil || fields == nil {
			return nil, errors.New("The video request requires a JSON object")
		}
		return fields, nil
	}
	if mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("The video request requires JSON or multipart/form-data")
	}
	r := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	var tree any = make(map[string]any)
	for {
		part, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("invalid video multipart request")
		}
		if part.FileName() != "" {
			_ = part.Close()
			return nil, errors.New("The video request requires HTTPS URLs for media references")
		}
		name := part.FormName()
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil || !utf8.Valid(data) {
			return nil, errors.New("invalid video multipart value")
		}
		path, err := yyVideoFieldPath(name)
		if err != nil {
			return nil, err
		}
		var val any = string(data)
		switch path[0] {
		case "model", "version", "operation", "prompt", "seconds", "resolution", "aspect_ratio", "size", "input_reference":
		default:
			if json.Valid(data) {
				val = json.RawMessage(data)
			}
		}
		tree, err = yyVideoSetFormField(tree, path, val)
		if err != nil {
			return nil, err
		}
	}
	data, err := json.Marshal(tree)
	if err != nil {
		return nil, err
	}
	err = json.Unmarshal(data, &fields)
	return fields, err
}

func yyVideoFieldPath(name string) ([]string, error) {
	base, rest, ok := strings.Cut(name, "[")
	if base == "" {
		return nil, errors.New("multipart field has no name")
	}
	parts := []string{base}
	for ok {
		key, tail, closed := strings.Cut(rest, "]")
		if !closed || len(parts) >= 16 || (tail != "" && tail[0] != '[') {
			return nil, errors.New("invalid multipart field path")
		}
		parts = append(parts, key)
		rest, ok = strings.CutPrefix(tail, "[")
	}
	return parts, nil
}

func yyVideoSetFormField(node any, path []string, value any) (any, error) {
	if len(path) == 0 {
		if node != nil {
			return nil, errors.New("duplicate multipart field")
		}
		return value, nil
	}
	key := path[0]
	index, err := strconv.Atoi(key)
	if key == "" || err == nil {
		items, ok := node.([]any)
		if node != nil && !ok {
			return nil, errors.New("conflicting multipart array field")
		}
		if key == "" {
			index = len(items)
			// Python SDK's array-of-objects form uses media_inputs[][kind], then
			// media_inputs[][role], etc., in element order.
			if len(path) > 1 && index > 0 {
				if last, ok := items[index-1].(map[string]any); ok && last[path[1]] == nil {
					index--
				}
			}
		}
		if index < 0 || index >= 128 {
			return nil, errors.New("multipart array index out of range")
		}
		for len(items) <= index {
			items = append(items, nil)
		}
		child, err := yyVideoSetFormField(items[index], path[1:], value)
		if err != nil {
			return nil, err
		}
		items[index] = child
		return items, nil
	}
	obj, ok := node.(map[string]any)
	if node != nil && !ok {
		return nil, errors.New("conflicting multipart object field")
	}
	if obj == nil {
		obj = make(map[string]any)
	}
	child, err := yyVideoSetFormField(obj[key], path[1:], value)
	if err != nil {
		return nil, err
	}
	obj[key] = child
	return obj, nil
}

func yyVideoAliasedSeconds(key string, raw json.RawMessage) (int, error) {
	text := string(raw)
	if key == "seconds" && len(raw) > 0 && raw[0] == '"' {
		if err := json.Unmarshal(raw, &text); err != nil {
			return 0, err
		}
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, errors.New("duration must be a whole number of seconds")
	}
	return n, nil
}

func yyVideoGeometry(fields map[string]json.RawMessage, spec videoModelSpec) (string, string, error) {
	res, hasRes, err := seedanceQueueAliases(fields, seedanceQueueString, "resolution")
	if err != nil {
		return "", "", err
	}
	res = strings.ToLower(strings.TrimSpace(res))
	ratio, hasRatio, err := seedanceQueueAliases(fields, seedanceQueueString, "aspect_ratio")
	if err != nil {
		return "", "", err
	}
	size, hasSize, err := seedanceQueueAliases(fields, seedanceQueueString, "size")
	if err != nil {
		return "", "", err
	}
	if hasSize {
		width, height, ok := strings.Cut(strings.ToLower(size), "x")
		w, e1 := strconv.Atoi(width)
		h, e2 := strconv.Atoi(height)
		if !ok || e1 != nil || e2 != nil || w <= 0 || h <= 0 || w > 8192 || h > 8192 {
			return "", "", errors.New("invalid video size")
		}
		sizedTier := yyVideoPixelTier(min(w, h))
		if sizedTier == "" || (hasRes && res != sizedTier) {
			return "", "", errors.New("size is unsupported or conflicts with resolution")
		}
		a, b := w, h
		for b != 0 {
			a, b = b, a%b
		}
		sizeRatio := fmt.Sprintf("%d:%d", w/a, h/a)
		if hasRatio && ratio != sizeRatio {
			return "", "", errors.New("size conflicts with aspect_ratio")
		}
		res, ratio = sizedTier, sizeRatio
	} else {
		if !hasRes {
			res = spec.defaultResolution
		}
		if !hasRatio {
			ratio = "16:9"
		}
	}
	if !slices.Contains(spec.resolutions, res) {
		return "", "", fmt.Errorf("video resolution must be one of %s", strings.Join(spec.resolutions, ", "))
	}
	return res, ratio, nil
}

type yyVideoMedia struct {
	Kind string `json:"kind"`
	Role string `json:"role"`
	URL  string `json:"url"`
}

func yyVideoMediaInputs(fields map[string]json.RawMessage) ([]yyVideoMedia, error) {
	if raw, ok := fields["input_reference"]; ok {
		if _, hasMedia := fields["media_inputs"]; hasMedia {
			return nil, errors.New("input_reference conflicts with media_inputs")
		}
		ref, err := seedanceQueueString("input_reference", raw)
		if err != nil {
			return nil, err
		}
		fields["media_inputs"], _ = json.Marshal([]yyVideoMedia{{Kind: "image", Role: "reference", URL: ref}})
		delete(fields, "input_reference")
	}
	var media []yyVideoMedia
	if raw, ok := fields["media_inputs"]; ok {
		if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") || json.Unmarshal(raw, &media) != nil {
			return nil, errors.New("media_inputs must be an array of media objects")
		}
	}
	return media, nil
}

func yyVideoInputs(media []yyVideoMedia, model string, spec videoModelSpec, info *GrokMediaRequestInfo) (string, error) {
	if IsYYCommonVideoModel(model) {
		return yyCommonMediaOperation(media, model, spec, info)
	}
	audios, firstFrames := 0, 0
	for _, m := range media {
		u, err := url.ParseRequestURI(m.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return "", errors.New("each media_inputs entry needs an HTTPS URL")
		}
		switch m.Kind {
		case "image":
			if m.Role == "last_frame" {
				return "", errors.New("This video model does not support a last frame")
			}
			if m.Role == "first_frame" {
				firstFrames++
			}
			info.InputImageURLs = append(info.InputImageURLs, m.URL)
		case "video":
			info.InputVideoURLs = append(info.InputVideoURLs, m.URL)
		case "audio":
			audios++
		default:
			return "", errors.New("media_inputs.kind must be image, video or audio")
		}
	}
	if firstFrames > 1 || (firstFrames > 0 && model == "minimax-h3") {
		return "", errors.New("unsupported first-frame input for this model")
	}
	if firstFrames > 0 && len(info.InputImageURLs) > 1 && (strings.HasPrefix(model, "seedance-2.0") || model == "kling-v4.0") {
		return "", fmt.Errorf("%s first frame and reference images cannot be combined", model)
	}
	if len(info.InputImageURLs) > spec.maxImages || len(info.InputVideoURLs) > spec.maxVideos || audios > spec.maxAudios {
		return "", fmt.Errorf("%s accepts at most %d images, %d videos and %d audios", model, spec.maxImages, spec.maxVideos, spec.maxAudios)
	}
	switch {
	case len(info.InputVideoURLs) > 0:
		return "video_to_video", nil
	case len(info.InputImageURLs) > 0:
		return "image_to_video", nil
	default:
		return "text_to_video", nil
	}
}

func ParseYYVideoRequest(contentType string, body []byte) (GrokMediaRequestInfo, []byte, error) {
	return parseYYVideoRequest(contentType, body, yyVideoSpecs)
}

func parseYYVideoRequest(contentType string, body []byte, catalog map[string]videoModelSpec) (GrokMediaRequestInfo, []byte, error) {
	var info GrokMediaRequestInfo
	fields, err := videoRequestFields(contentType, body)
	if err != nil {
		return info, nil, err
	}
	model, err := seedanceQueueString("model", fields["model"])
	spec, ok := catalog[model]
	if err != nil || !ok {
		return info, nil, errors.New("unsupported video model for this group")
	}
	prompt, err := seedanceQueueString("prompt", fields["prompt"])
	if err != nil {
		return info, nil, err
	}
	info.Model, info.Prompt, info.N = model, prompt, 1
	if raw, ok := fields["version"]; ok {
		v, err := seedanceQueueString("version", raw)
		if err != nil || v != "video.v1" {
			return info, nil, errors.New("version must be video.v1")
		}
	} else {
		fields["version"] = json.RawMessage(`"video.v1"`)
	}
	dur, present, err := seedanceQueueAliases(fields, yyVideoAliasedSeconds, "duration_seconds", "seconds", "duration")
	if err != nil {
		return info, nil, err
	}
	if !present {
		dur = spec.defaultDuration
	}
	if dur < spec.minDuration || dur > spec.maxDuration {
		return info, nil, fmt.Errorf("%s requires %d–%d seconds", model, spec.minDuration, spec.maxDuration)
	}
	res, ratio, err := yyVideoGeometry(fields, spec)
	if err != nil {
		return info, nil, err
	}
	common := IsYYCommonVideoModel(model)
	if common {
		if err := yyCommonNormalizeMediaAliases(model, fields); err != nil {
			return info, nil, err
		}
	}
	media, err := yyVideoMediaInputs(fields)
	if err != nil {
		return info, nil, err
	}
	op, err := yyVideoInputs(media, model, spec, &info)
	if err != nil {
		return info, nil, err
	}
	// Flash accepts standalone audio through automatic task selection. Forcing
	// text_to_video prevents that selection. An explicit size or resolution
	// still determines the output and the price tier.
	flashAudioOnly := isYYStandaloneFlashAudio(model, media)
	if raw, explicit := fields["operation"]; explicit {
		explicitOp, err := seedanceQueueString("operation", raw)
		if err != nil {
			return info, nil, err
		}
		if common && explicitOp != op {
			return info, nil, fmt.Errorf("%s requires operation %s for these media_inputs", model, op)
		}
	} else if !flashAudioOnly {
		fields["operation"], _ = json.Marshal(op)
	}
	if raw, ok := fields["options"]; ok && !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return info, nil, errors.New("options must be a JSON object")
	}
	if common {
		if err := validateYYCommonParameters(model, prompt, dur, ratio, fields["options"], len(info.InputVideoURLs)); err != nil {
			return info, nil, err
		}
	}
	if model == "kling-v4.0" && gjson.GetBytes(fields["options"], "generate_audio").Type == gjson.False {
		return info, nil, errors.New("This model always includes audio")
	}
	fields["duration_seconds"], _ = json.Marshal(dur)
	fields["resolution"], _ = json.Marshal(res)
	fields["aspect_ratio"], _ = json.Marshal(ratio)
	info.DurationSeconds, info.Resolution, info.AspectRatio = dur, res, ratio
	info.Size = videoPixelSize(res, ratio)
	payload, err := json.Marshal(fields)
	return info, payload, err
}

func isYYStandaloneFlashAudio(model string, media []yyVideoMedia) bool {
	if model != "seedance-2.5-flash" || len(media) == 0 {
		return false
	}
	for _, input := range media {
		if input.Kind != "audio" {
			return false
		}
	}
	return true
}
