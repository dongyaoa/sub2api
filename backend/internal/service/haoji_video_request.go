package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
)

const haojiJSONLimit = 64 << 20

// Request validation, capability discovery and reference reservations share
// the same limits. Output duration and total reference duration can differ.
type haojiVideoSpec struct {
	videoModelSpec
	maxPrompt, maxReferences              int
	maxReferenceSeconds                   float64
	billingMode                           BillingMode
	firstFrame, lastFrame, lastFrameAlone bool
	adaptive, audioOnly                   bool
}

var haojiVideoSpecs = map[string]haojiVideoSpec{
	"happywan": {
		videoModelSpec: videoModelSpec{[]string{"480p", "720p", "1080p"}, "720p", 4, 45, 4, 50, 10, 10},
		maxPrompt:      15000, maxReferences: 70, maxReferenceSeconds: 45.2, billingMode: BillingModePerRequest,
		firstFrame: true, lastFrame: true, adaptive: true,
	},
	"happywan-seconds": {
		videoModelSpec: videoModelSpec{[]string{"480p", "720p", "1080p"}, "720p", 4, 45, 4, 50, 10, 10},
		maxPrompt:      15000, maxReferences: 70, maxReferenceSeconds: 45.2, billingMode: BillingModeVideo,
		firstFrame: true, lastFrame: true, adaptive: true,
	},
	"seedance-2.5": {
		videoModelSpec: videoModelSpec{[]string{"480p", "720p", "1080p"}, "720p", 4, 30, 4, 30, 10, 10},
		maxPrompt:      10000, maxReferences: 50, maxReferenceSeconds: 30.2, billingMode: BillingModeVideo,
		firstFrame: true, lastFrame: true, adaptive: true, audioOnly: true,
	},
	"seedance-2.6": {
		videoModelSpec: videoModelSpec{[]string{"720p", "1080p", "4k"}, "720p", 4, 30, 4, 30, 10, 10},
		maxPrompt:      10000, maxReferences: 50, maxReferenceSeconds: 30.2, billingMode: BillingModeVideo,
		firstFrame: true, lastFrame: true, adaptive: true, audioOnly: true,
	},
	"pixverse-v7": {
		videoModelSpec: videoModelSpec{[]string{"480p", "720p", "1080p", "2k"}, "720p", 4, 60, 4, 30, 5, 5},
		maxPrompt:      10000, maxReferences: 40, maxReferenceSeconds: 30, billingMode: BillingModeVideo,
		firstFrame: true, audioOnly: true,
	},
	"seedance-2.0-fast": {
		videoModelSpec: videoModelSpec{[]string{"480p", "720p"}, "720p", 4, 15, 4, 9, 3, 3},
		maxPrompt:      5000, maxReferences: 12, maxReferenceSeconds: 15, billingMode: BillingModePerRequest,
		adaptive: true,
	},
	"seedance-2.6-flash": {
		videoModelSpec: videoModelSpec{[]string{"720p"}, "720p", 4, 30, 4, 10, 5, 5},
		maxPrompt:      5000, maxReferences: 20, maxReferenceSeconds: 30, billingMode: BillingModePerRequest,
		adaptive: true, audioOnly: true,
	},
	"muse2": {
		videoModelSpec: videoModelSpec{[]string{"720p"}, "720p", 4, 30, 10, 16, 3, 0},
		maxPrompt:      8000, maxReferences: 19, maxReferenceSeconds: 30, billingMode: BillingModeVideo,
		firstFrame: true, lastFrame: true, lastFrameAlone: true,
	},
}

// These are the provider's exact wire sizes. Reducing dimensions to a ratio
// would reject 854x480, and the short edge alone cannot identify adaptive sizes.
var haojiRatios = []string{"16:9", "9:16", "4:3", "3:4", "1:1", "21:9", "adaptive"}
var haojiSizes = map[string][]string{
	"480p":  {"854x480", "480x854", "640x480", "480x640", "480x480", "1120x480", "adaptive-480p"},
	"720p":  {"1280x720", "720x1280", "960x720", "720x960", "720x720", "1680x720", "adaptive-720p"},
	"1080p": {"1920x1080", "1080x1920", "1440x1080", "1080x1440", "1080x1080", "2520x1080", "adaptive-1080p"},
	"2k":    {"2560x1440", "1440x2560", "1920x1440", "1440x1920", "1440x1440", "3360x1440"},
	"4k":    {"3840x2160", "2160x3840", "2880x2160", "2160x2880", "2160x2160", "5040x2160", "adaptive-4k"},
}

func haojiSizeInfo(size string) (resolution, ratio string) {
	for res, sizes := range haojiSizes {
		if i := slices.Index(sizes, size); i >= 0 {
			return res, haojiRatios[i]
		}
	}
	return "", ""
}

func haojiVideoDimensions(payload []byte) (seconds, size, resolution string) {
	seconds = gjson.GetBytes(payload, "seconds").String()
	size = gjson.GetBytes(payload, "size").String()
	resolution, _ = haojiSizeInfo(size)
	return
}

// The router reads the first model key. Do not let decoding a duplicate key
// later change the model, billing inputs or media seen by the upstream.
func haojiVideoJSON(body []byte) (map[string]any, error) {
	invalid := errors.New("video request must be a JSON object")
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') || !utf8.Valid(body) {
		return nil, invalid
	}
	fields := make(map[string]any)
	for decoder.More() {
		token, err := decoder.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, invalid
		}
		if _, duplicate := fields[key]; duplicate {
			return nil, fmt.Errorf("duplicate video field %.64q", key)
		}
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, invalid
		}
		fields[key] = value
	}
	closeToken, err := decoder.Token()
	if err != nil || closeToken != json.Delim('}') || len(bytes.TrimSpace(body[decoder.InputOffset():])) != 0 {
		return nil, invalid
	}
	return fields, nil
}

// NormalizeHaojiVideoRequest produces a single JSON representation for
// moderation, hashing, pricing and the upstream POST, including for SDK forms.
func NormalizeHaojiVideoRequest(contentType string, body []byte) ([]byte, error) {
	if len(body) > haojiJSONLimit {
		return nil, errors.New("video request exceeds 64 MiB")
	}
	if contentType == "" {
		contentType = "application/json"
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, errors.New("invalid Content-Type")
	}
	var fields map[string]any
	isForm := mediaType == "multipart/form-data"
	switch {
	case mediaType == "application/json":
		fields, err = haojiVideoJSON(body)
	case isForm && params["boundary"] != "":
		fields, err = haojiVideoForm(multipart.NewReader(bytes.NewReader(body), params["boundary"]))
	default:
		return nil, errors.New("expected application/json or multipart/form-data")
	}
	if err != nil {
		return nil, err
	}
	model, _ := fields["model"].(string)
	spec, ok := haojiVideoSpecs[model]
	if !ok {
		return nil, errors.New("unsupported video model")
	}
	for key, value := range fields {
		switch key {
		case "model", "prompt", "size", "resolution", "aspect_ratio", "mode":
			if s, ok := value.(string); !ok || strings.TrimSpace(s) == "" {
				return nil, fmt.Errorf("%s must be a non-empty string", key)
			}
		case "seconds", "duration", "reference_images", "reference_image_urls", "reference_videos", "reference_audios",
			"first_frame", "last_frame", "input_reference", "image":
		case "enable_audio":
			if value != true {
				return nil, errors.New("enable_audio must be true")
			}
		case "extra_parameters":
			extra, _ := value.(map[string]any)
			_, valid := extra["keep_clip_sound"].(bool)
			if model != "muse2" || len(extra) != 1 || !valid {
				return nil, errors.New("only muse2 accepts extra_parameters.keep_clip_sound as a boolean")
			}
		case "metadata":
			meta, _ := value.(map[string]any)
			id, _ := meta["client_request_id"].(string)
			if len(meta) != 1 || strings.TrimSpace(id) == "" || utf8.RuneCountInString(id) > 200 || strings.ContainsAny(id, "/\\\r\n") {
				return nil, errors.New("metadata requires only client_request_id (1–200 characters without slashes or line breaks)")
			}
		default:
			return nil, fmt.Errorf("unsupported video field %.64q", key)
		}
	}
	prompt, _ := fields["prompt"].(string)
	seconds := 0
	for _, name := range []string{"duration", "seconds"} {
		if value, present := fields[name]; present {
			text, _ := value.(string)
			if number, ok := value.(json.Number); ok {
				text = number.String()
			}
			n, err := strconv.Atoi(text)
			if err != nil || n < spec.minDuration || n > spec.maxDuration {
				return nil, fmt.Errorf("%s requires %d–%d whole seconds", model, spec.minDuration, spec.maxDuration)
			}
			if seconds != 0 && seconds != n {
				return nil, errors.New("duration conflicts with seconds")
			}
			seconds = n
		}
	}
	if seconds == 0 {
		switch {
		case isForm:
			// The multipart API defaults to four seconds, even though
			// muse2 has a ten-second default on the JSON endpoint.
			seconds = 4
		case model == "muse2":
			seconds = spec.defaultDuration
		default:
			return nil, errors.New("seconds or duration is required")
		}
	}
	delete(fields, "duration")
	fields["seconds"] = seconds
	if err := haojiVideoReferences(fields, model, spec, utf8.RuneCountInString(prompt)); err != nil {
		return nil, err
	}
	if err := haojiVideoGeometry(fields, model, spec, isForm); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(fields)
	if len(payload) > haojiJSONLimit {
		return nil, errors.New("encoded video request exceeds 64 MiB")
	}
	return payload, err
}

func haojiVideoGeometry(fields map[string]any, model string, spec haojiVideoSpec, form bool) error {
	res, _ := fields["resolution"].(string)
	size, _ := fields["size"].(string)
	ratio, _ := fields["aspect_ratio"].(string)
	res, size, ratio = strings.ToLower(res), strings.ToLower(size), strings.ToLower(ratio)
	if form && haojiSizes[size] != nil {
		if res != "" && size != res {
			return errors.New("size conflicts with resolution")
		}
		res, size = size, ""
	}
	if size != "" {
		tier, aspect := haojiSizeInfo(size)
		if tier == "" || (res != "" && res != tier) || (ratio != "" && ratio != aspect) {
			return errors.New("size is unsupported or conflicts with resolution or aspect_ratio")
		}
		res, ratio = tier, aspect
	} else if form {
		if res == "" {
			res = spec.defaultResolution
		}
		if ratio == "" {
			ratio = "9:16"
		}
	} else if fields["mode"] != nil && ratio == "" {
		ratio = "16:9"
		if fields["reference_images"] != nil || fields["reference_videos"] != nil {
			ratio = "adaptive"
		}
	}
	if !slices.Contains(spec.resolutions, res) {
		return fmt.Errorf("%s requires size or resolution (%s) with aspect_ratio", model, strings.Join(spec.resolutions, ", "))
	}
	i := slices.Index(haojiRatios, ratio)
	if i < 0 || i >= len(haojiSizes[res]) || (!spec.adaptive && ratio == "adaptive") {
		return fmt.Errorf("missing or unsupported aspect_ratio for %s", model)
	}
	fields["size"] = haojiSizes[res][i]
	delete(fields, "resolution")
	delete(fields, "aspect_ratio")
	return nil
}

func haojiVideoReferences(fields map[string]any, model string, spec haojiVideoSpec, promptLen int) error {
	if (model == "happywan" || model == "happywan-seconds") && promptLen > 5000 {
		spec.maxImages = 45
	}
	for _, key := range []string{"input_reference", "image"} {
		if value, ok := fields[key]; ok {
			if _, exists := fields["first_frame"]; exists {
				return errors.New("only one of first_frame, image and input_reference is allowed")
			}
			if s, ok := value.(string); ok {
				value = map[string]any{"image_url": s}
			}
			fields["first_frame"] = value
			delete(fields, key)
		}
	}
	_, first := fields["first_frame"]
	_, last := fields["last_frame"]
	if first && !spec.firstFrame || last && !spec.lastFrame {
		return fmt.Errorf("%s does not support the requested frame controls; use reference_images", model)
	}
	if last && !first && !spec.lastFrameAlone {
		return errors.New("last_frame requires first_frame")
	}
	frames := first || last
	for _, name := range []string{"first_frame", "last_frame"} {
		if value, ok := fields[name]; ok {
			if err := haojiReference(value, "image", model); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
	}
	if frames && model != "muse2" {
		spec.maxPrompt = 5000
	}
	if promptLen > spec.maxPrompt {
		return fmt.Errorf("prompt must not exceed %d characters", spec.maxPrompt)
	}
	if urls, present := fields["reference_image_urls"]; present {
		if _, exists := fields["reference_images"]; exists {
			return errors.New("reference_image_urls conflicts with reference_images")
		}
		items, ok := urls.([]any)
		if !ok || len(items) > spec.maxImages {
			return fmt.Errorf("reference_image_urls must be an array of at most %d URLs", spec.maxImages)
		}
		for i, item := range items {
			items[i] = map[string]any{"image_url": item}
		}
		fields["reference_images"] = items
		delete(fields, "reference_image_urls")
	}
	total := 0
	for kind, limit := range map[string]int{"image": spec.maxImages, "video": spec.maxVideos, "audio": spec.maxAudios} {
		field := "reference_" + kind + "s"
		value, ok := fields[field]
		if !ok {
			continue
		}
		items, ok := value.([]any)
		if !ok || len(items) > limit {
			return fmt.Errorf("%s must be an array of at most %d references", field, limit)
		}
		if len(items) == 0 {
			delete(fields, field)
			continue
		}
		total += len(items)
		if total > spec.maxReferences {
			return fmt.Errorf("%s accepts at most %d references in total", model, spec.maxReferences)
		}
		for i, item := range items {
			if err := haojiReference(item, kind, model); err != nil {
				return fmt.Errorf("%s[%d]: %w", field, i, err)
			}
		}
	}
	visual := fields["reference_images"] != nil || fields["reference_videos"] != nil
	refs := visual || fields["reference_audios"] != nil
	if frames && refs {
		return errors.New("frame controls cannot be combined with references")
	}
	if promptLen == 0 && !(model == "muse2" && (visual || frames)) {
		return errors.New("prompt is required")
	}
	if !spec.audioOnly && refs && !visual {
		return fmt.Errorf("%s audio requires a reference image or video", model)
	}
	if extra, ok := fields["extra_parameters"].(map[string]any); ok && extra["keep_clip_sound"] == true && fields["reference_videos"] == nil {
		return errors.New("keep_clip_sound requires reference_videos")
	}
	if mode, ok := fields["mode"]; ok {
		if (mode != "reference" && mode != "t2v") || (mode == "reference") != refs || frames {
			return errors.New("mode must be t2v without media or reference with reference media; omit mode for frames")
		}
	}
	return nil
}

func haojiMediaLimit(kind string) int64 {
	if kind == "audio" {
		return 15 << 20
	}
	return 32 << 20
}

func haojiReference(item any, kind, model string) error {
	obj, _ := item.(map[string]any)
	raw, _ := obj[kind+"_url"].(string)
	if len(obj) != 1 || raw == "" {
		return fmt.Errorf("expected an object with only %s_url", kind)
	}
	if strings.HasPrefix(raw, "data:") {
		header, payload, found := strings.Cut(raw, ",")
		mimeType, encoded := strings.CutSuffix(header[5:], ";base64")
		if !found || !encoded || !haojiMediaType(kind, mimeType) {
			return fmt.Errorf("unsupported inline %s format", kind)
		}
		limit := haojiMediaLimit(kind)
		if model == "muse2" && kind == "image" {
			limit = 25 << 20
		}
		reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))
		n, err := io.Copy(io.Discard, io.LimitReader(reader, limit+1))
		if err != nil || n == 0 || n > limit {
			return fmt.Errorf("invalid or oversized base64 %s", kind)
		}
		return nil
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() == "" || urlvalidator.IsBlockedHost(strings.TrimSuffix(u.Hostname(), ".")) {
		return errors.New("expected a public HTTP(S) media URL without credentials")
	}
	return nil
}

func haojiMediaType(kind, mimeType string) bool {
	switch mimeType {
	case "image/png", "image/jpeg", "image/gif":
		return kind == "image"
	case "video/mp4":
		return kind == "video"
	case "audio/mpeg", "audio/wav", "audio/x-wav", "audio/mp3":
		return kind == "audio"
	}
	return false
}

// Forms can repeat a reference part and use URLs and files in the same list.
// Build the documented JSON structure before applying the model's limits.
func haojiVideoForm(reader *multipart.Reader) (map[string]any, error) {
	fields := make(map[string]any)
	media := make(map[string][]any)
	for count := 0; ; count++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil || count >= 96 {
			return nil, errors.New("invalid or oversized video form")
		}
		name := strings.TrimSuffix(part.FormName(), "[]")
		kind := ""
		switch name {
		case "images", "reference_images", "videos", "reference_videos", "audios", "reference_audios":
			kind = strings.TrimSuffix(strings.TrimPrefix(name, "reference_"), "s")
			name = "reference_" + kind + "s"
		case "first_frame", "last_frame", "input_reference", "image":
			kind = "image"
		case "ratio":
			name = "aspect_ratio"
		case "generate_audio":
			name = "enable_audio"
		case "model", "prompt", "seconds", "duration", "size", "resolution", "aspect_ratio", "enable_audio", "extra_parameters":
		default:
			return nil, fmt.Errorf("unsupported video form field %.64q", name)
		}
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, errors.New("invalid multipart field")
		}
		var value string
		if part.FileName() != "" {
			if kind == "" || int64(len(data)) > haojiMediaLimit(kind) {
				return nil, fmt.Errorf("unexpected or oversized file for %s", name)
			}
			mimeType := http.DetectContentType(data)
			// MP3 streams need not have an ID3 tag.
			if kind == "audio" && len(data) >= 4 && data[0] == 0xff && data[1]&0xe6 == 0xe2 {
				mimeType = "audio/mpeg"
			}
			if mimeType == "audio/x-wav" {
				mimeType = "audio/wav"
			}
			if !haojiMediaType(kind, mimeType) {
				return nil, fmt.Errorf("unsupported file format for %s", name)
			}
			value = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
		} else if utf8.Valid(data) {
			value = string(data)
		} else {
			return nil, errors.New("invalid multipart text")
		}
		if kind != "" {
			media[name] = append(media[name], map[string]any{kind + "_url": value})
			continue
		}
		if _, exists := fields[name]; exists {
			return nil, fmt.Errorf("duplicate video form field %s", name)
		}
		switch {
		case name == "extra_parameters":
			extra, err := haojiVideoJSON(data)
			if err != nil {
				return nil, errors.New("extra_parameters must be a JSON object")
			}
			fields[name] = extra
		case name == "enable_audio":
			fields[name] = value == "true"
		case name == "aspect_ratio" && value == "keep_ratio":
			fields[name] = "adaptive"
		default:
			fields[name] = value
		}
	}
	for name, refs := range media {
		switch {
		case strings.HasPrefix(name, "reference_"):
			fields[name] = refs
		case len(refs) == 1:
			fields[name] = refs[0]
		case name == "image" && media["reference_images"] == nil:
			fields["reference_images"] = refs
		default:
			return nil, fmt.Errorf("conflicting or duplicate %s references", name)
		}
	}
	return fields, nil
}
