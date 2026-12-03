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
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

var seedanceQueueSizes = map[string]string{
	"16:9": "1280x720", "9:16": "720x1280", "1:1": "960x960",
	"4:3": "1112x834", "3:4": "834x1112", "21:9": "1470x630",
}

// SeedanceQueueVideoDimensions reconstructs OpenAI's seconds and size fields
// from a canonical queue submission stored with the video task.
func SeedanceQueueVideoDimensions(payload []byte) (seconds, size string) {
	seconds = gjson.GetBytes(payload, "duration").String()
	if seconds == "" {
		seconds = "4"
	}
	size = seedanceQueueSizes[gjson.GetBytes(payload, "aspect_ratio").String()]
	if size == "" {
		size = seedanceQueueSizes["16:9"]
	}
	return seconds, size
}

func seedanceQueueReferenceField(key string) bool {
	switch key {
	case "images", "image_urls", "videos", "video_urls", "audios", "audio_urls":
		return true
	}
	return false
}

// seedanceQueueFields keeps arbitrary JSON extensions intact. Multipart text fields
// are decoded for SDKs that encode scalars as strings and arrays as repeated parts.
func seedanceQueueFields(contentType string, body []byte) (map[string]json.RawMessage, error) {
	fields := make(map[string]json.RawMessage)
	mediaType := "application/json"
	var params map[string]string
	if contentType != "" {
		var err error
		mediaType, params, err = mime.ParseMediaType(contentType)
		if err != nil {
			return nil, errors.New("invalid Content-Type")
		}
	}
	if mediaType == "application/json" {
		if !utf8.Valid(body) || json.Unmarshal(body, &fields) != nil || fields == nil {
			return nil, errors.New("request body must be a JSON object")
		}
		return fields, nil
	}
	if mediaType != "multipart/form-data" || params["boundary"] == "" {
		return nil, errors.New("expected application/json or multipart/form-data")
	}
	reader := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	lists := make(map[string][]string)
	indexed := make(map[string]map[int]string)
	dimensions := make(map[string]int)
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("invalid multipart request")
		}
		rawName := part.FormName()
		name := strings.TrimSuffix(rawName, "[]")
		if name == "" {
			return nil, errors.New("multipart part has no field name")
		}
		if part.FileName() != "" {
			_ = part.Close()
			return nil, errors.New("Seedance reference files must be supplied as HTTP(S) URLs")
		}
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil || !utf8.Valid(data) {
			return nil, errors.New("invalid multipart field")
		}
		// SDKs may encode nested objects and indexed arrays as form field names.
		if parent, index, bracketed := strings.Cut(rawName, "["); bracketed && strings.HasSuffix(index, "]") {
			index = strings.TrimSuffix(index, "]")
			if parent == "image_size" {
				value, err := strconv.Atoi(strings.TrimSpace(string(data)))
				_, duplicate := dimensions[index]
				if (index != "width" && index != "height") || err != nil || value <= 0 || duplicate {
					return nil, errors.New("invalid multipart image_size dimensions")
				}
				dimensions[index] = value
				continue
			}
			if index != "" && seedanceQueueReferenceField(parent) {
				position, err := strconv.Atoi(index)
				if err != nil || position < 0 || position >= 30 {
					return nil, fmt.Errorf("invalid %s reference index", parent)
				}
				if indexed[parent] == nil {
					indexed[parent] = make(map[int]string)
				}
				if _, duplicate := indexed[parent][position]; duplicate {
					return nil, fmt.Errorf("duplicate %s reference index", parent)
				}
				indexed[parent][position] = string(data)
				continue
			}
		}
		if seedanceQueueReferenceField(name) {
			if text := strings.TrimSpace(string(data)); strings.HasPrefix(text, "[") {
				var urls []string
				if err := json.Unmarshal(data, &urls); err != nil {
					return nil, fmt.Errorf("%s must be an array of URLs", name)
				}
				lists[name] = append(lists[name], urls...)
			} else {
				lists[name] = append(lists[name], string(data))
			}
			continue
		}
		if _, exists := fields[name]; exists {
			return nil, fmt.Errorf("duplicate multipart field %s", name)
		}
		switch name {
		case "model", "prompt", "seconds", "aspect_ratio", "ratio", "resolution", "size", "input_reference":
			fields[name], _ = json.Marshal(string(data))
		default:
			if json.Valid(data) {
				fields[name] = data
			} else {
				fields[name], _ = json.Marshal(string(data))
			}
		}
	}
	for name, refs := range indexed {
		if _, mixed := lists[name]; mixed {
			return nil, fmt.Errorf("mixed indexed and unindexed multipart %s", name)
		}
		for i := 0; i < len(refs); i++ {
			ref, ok := refs[i]
			if !ok {
				return nil, fmt.Errorf("missing %s reference index %d", name, i)
			}
			lists[name] = append(lists[name], ref)
		}
	}
	if len(dimensions) > 0 {
		if _, duplicate := fields["image_size"]; duplicate || len(dimensions) != 2 {
			return nil, errors.New("conflicting or incomplete multipart image_size dimensions")
		}
		fields["image_size"], _ = json.Marshal(dimensions)
	}
	for name, urls := range lists {
		fields[name], _ = json.Marshal(urls)
	}
	return fields, nil
}

// Aliases are removed from the upstream body after conversion. Equal aliases are
// harmless, while conflicting spellings must not silently change the generation.
func seedanceQueueAliases[T any](fields map[string]json.RawMessage, parse func(string, json.RawMessage) (T, error), names ...string) (T, bool, error) {
	var out T
	found := false
	for _, name := range names {
		raw, ok := fields[name]
		if !ok {
			continue
		}
		value, err := parse(name, raw)
		if err != nil {
			return out, false, err
		}
		if found && !reflect.DeepEqual(out, value) {
			return out, false, fmt.Errorf("conflicting values for %s", strings.Join(names, " and "))
		}
		out, found = value, true
		delete(fields, name)
	}
	return out, found, nil
}

func seedanceQueueString(name string, raw json.RawMessage) (string, error) {
	var s string
	if json.Unmarshal(raw, &s) != nil || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%s must be a non-empty string", name)
	}
	return s, nil
}

func seedanceQueueSeconds(name string, raw json.RawMessage) (int, error) {
	text := string(raw)
	if name == "seconds" && len(raw) > 0 && raw[0] == '"' {
		var err error
		text, err = seedanceQueueString(name, raw)
		if err != nil {
			return 0, err
		}
	}
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 4 || n > 30 {
		return 0, errors.New("duration must be an integer between 4 and 30 seconds")
	}
	return n, nil
}

func seedanceQueueRefs(name string, raw json.RawMessage) ([]string, error) {
	var urls []string
	if name == "input_reference" {
		s, err := seedanceQueueString(name, raw)
		if err != nil {
			return nil, err
		}
		urls = []string{s}
	} else if !strings.HasPrefix(strings.TrimSpace(string(raw)), "[") || json.Unmarshal(raw, &urls) != nil {
		return nil, fmt.Errorf("%s must be an array of URLs", name)
	}
	for i, ref := range urls {
		ref = strings.TrimSpace(ref)
		u, err := url.ParseRequestURI(ref)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil {
			return nil, fmt.Errorf("%s reference %d must be an HTTP(S) URL", name, i+1)
		}
		urls[i] = ref
	}
	return urls, nil
}

func seedanceQueueSize(name string, raw json.RawMessage) (string, error) {
	if len(raw) > 0 && raw[0] == '{' {
		var size struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		}
		if json.Unmarshal(raw, &size) != nil || size.Width <= 0 || size.Height <= 0 {
			return "", fmt.Errorf("invalid %s dimensions", name)
		}
		return fmt.Sprintf("%dx%d", size.Width, size.Height), nil
	}
	s, err := seedanceQueueString(name, raw)
	return strings.ToLower(strings.TrimSpace(s)), err
}

func seedanceQueueGeometry(fields map[string]json.RawMessage) (string, string, error) {
	ratio, hasRatio, err := seedanceQueueAliases(fields, seedanceQueueString, "aspect_ratio", "ratio")
	if err != nil {
		return "", "", err
	}
	if hasRatio {
		ratio = strings.TrimSpace(ratio)
		if _, ok := seedanceQueueSizes[ratio]; !ok {
			return "", "", errors.New("unsupported Seedance aspect ratio")
		}
	}
	res, hasRes, err := seedanceQueueAliases(fields, seedanceQueueString, "resolution")
	if err != nil {
		return "", "", err
	}
	if hasRes && !strings.EqualFold(strings.TrimSpace(res), "720p") {
		return "", "", errors.New("resolution must be 720p")
	}
	// A tier ("720P") and explicit OpenAI size can accompany each other. Compare
	// their implied aspect ratios only when both actually prescribe dimensions.
	nativeSize := fields["image_size"]
	for _, name := range []string{"image_size", "size"} {
		size, found, sizeErr := seedanceQueueAliases(fields, seedanceQueueSize, name)
		if sizeErr != nil {
			return "", "", sizeErr
		}
		if !found {
			continue
		}
		if nativeSize == nil {
			value := size
			if value == "720p" {
				value = "720P"
			}
			nativeSize, _ = json.Marshal(value)
		}
		if size == "720p" {
			continue
		}
		sizeRatio := ""
		for candidate, dimensions := range seedanceQueueSizes {
			if dimensions == size {
				sizeRatio = candidate
				break
			}
		}
		if sizeRatio == "" {
			return "", "", fmt.Errorf("%s must be 720P or a supported Seedance output size", name)
		}
		if hasRatio && sizeRatio != ratio {
			return "", "", errors.New("size and aspect ratio specify conflicting dimensions")
		}
		ratio, hasRatio = sizeRatio, true
	}
	if !hasRatio {
		ratio = "16:9"
	}
	if nativeSize != nil {
		fields["image_size"] = nativeSize
	}
	return ratio, seedanceQueueSizes[ratio], nil
}

// ParseSeedanceQueueRequest returns moderation/billing metadata and a native
// queue payload. The upstream model is supplied in the submission URL.
func ParseSeedanceQueueRequest(contentType string, body []byte) (GrokMediaRequestInfo, []byte, error) {
	var info GrokMediaRequestInfo
	fields, err := seedanceQueueFields(contentType, body)
	if err != nil {
		return info, nil, err
	}
	if raw, ok := fields["sync_mode"]; ok {
		if !bytes.Equal(bytes.TrimSpace(raw), []byte("false")) {
			return info, nil, errors.New("sync_mode must be false for asynchronous video tasks")
		}
		delete(fields, "sync_mode")
	}
	model, _, err := seedanceQueueAliases(fields, seedanceQueueString, "model")
	if err != nil || !IsSeedanceQueueModel(model) {
		return info, nil, errors.New("model must be seedance-2.5 or seedance-2.5-pro")
	}
	prompt, err := seedanceQueueString("prompt", fields["prompt"])
	if err != nil {
		return info, nil, err
	}
	if utf8.RuneCountInString(prompt) > 20000 {
		return info, nil, errors.New("prompt must not exceed 20000 characters")
	}
	duration, hasDuration, err := seedanceQueueAliases(fields, seedanceQueueSeconds, "duration", "seconds")
	if err != nil {
		return info, nil, err
	}
	ratio, size, err := seedanceQueueGeometry(fields)
	if err != nil {
		return info, nil, err
	}
	images, hasImages, err := seedanceQueueAliases(fields, seedanceQueueRefs, "images", "image_urls", "input_reference")
	if err != nil {
		return info, nil, err
	}
	videos, hasVideos, err := seedanceQueueAliases(fields, seedanceQueueRefs, "videos", "video_urls")
	if err != nil {
		return info, nil, err
	}
	audios, hasAudios, err := seedanceQueueAliases(fields, seedanceQueueRefs, "audios", "audio_urls")
	if err != nil {
		return info, nil, err
	}
	if len(videos) > 10 || len(audios) > 10 || len(images)+len(videos)+len(audios) > 30 {
		return info, nil, errors.New("Seedance allows at most 10 videos, 10 audios and 30 references in total")
	}
	if model == "seedance-2.5-pro" && len(audios) > 0 && len(images) == 0 {
		return info, nil, errors.New("Seedance Pro audio references require an image reference")
	}
	minimum := 4
	if model == "seedance-2.5-pro" && (len(images) > 9 || len(videos) > 0 || len(audios) > 0) {
		minimum = 5
	}
	if !hasDuration {
		duration = minimum
	}
	if duration < minimum {
		return info, nil, errors.New("Seedance Pro requires at least 5 seconds for these references")
	}
	fields["duration"], _ = json.Marshal(duration)
	fields["aspect_ratio"], _ = json.Marshal(ratio)
	fields["resolution"] = json.RawMessage(`"720p"`)
	if hasImages {
		fields["images"], _ = json.Marshal(images)
	}
	if hasVideos {
		fields["videos"], _ = json.Marshal(videos)
	}
	if hasAudios {
		fields["audios"], _ = json.Marshal(audios)
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return info, nil, err
	}
	info = GrokMediaRequestInfo{Model: model, Prompt: prompt, N: 1, DurationSeconds: duration, Resolution: "720p", AspectRatio: ratio, Size: size, InputImageURLs: images, InputVideoURLs: videos}
	return info, payload, nil
}
