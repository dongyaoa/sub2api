package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
)

// Models exposed by a YY 【视频+图片】通用 key. Keep this catalog separate
// from the official YY group and from the identically named native Muse model.
var yyCommonVideoSpecs = map[string]yyVideoSpec{
	"muse-video":     {[]string{"720p"}, "720p", 5, 10, 10, 4, 0, 0},
	"muse-video-60s": {[]string{"720p"}, "720p", 5, 60, 5, 8, 1, 1},
	"magi-2":         {[]string{"1080p"}, "1080p", 4, 25, 5, 10, 5, 5},
}

func IsYYCommonVideoModel(model string) bool {
	_, ok := yyCommonVideoSpecs[model]
	return ok
}

func ParseYYCommonVideoRequest(contentType string, body []byte) (GrokMediaRequestInfo, []byte, error) {
	return parseYYVideoRequest(contentType, body, yyCommonVideoSpecs)
}

// Normalize alternate URL lists before validating limits and selecting the
// request's price tier. Native media_inputs objects (including extensions)
// remain intact and in their original order.
func yyCommonNormalizeMediaAliases(model string, fields map[string]json.RawMessage) error {
	var media []yyVideoMedia
	found := false
	for _, field := range []string{"first_frame", "last_frame"} {
		if _, ok := fields[field]; ok {
			return errors.New("YY common video does not support frame-control fields")
		}
	}
	refList := func(name string, raw json.RawMessage) ([]string, error) {
		var refs []string
		if name == "image" {
			if len(raw) > 0 && raw[0] == '{' {
				var item map[string]json.RawMessage
				if json.Unmarshal(raw, &item) != nil || len(item) != 1 {
					return nil, errors.New("image must be a URL or an object containing only url")
				}
				raw = item["url"]
			}
			uri, err := seedanceQueueString("image", raw)
			if err != nil {
				return nil, err
			}
			return []string{uri}, nil
		}
		if len(raw) == 0 || raw[0] != '[' || json.Unmarshal(raw, &refs) != nil {
			return nil, fmt.Errorf("%s must be an array of media URLs", name)
		}
		return refs, nil
	}
	audioRole := "audio_reference"
	if model == "magi-2" {
		audioRole = "reference"
	}
	for _, ref := range []struct {
		kind, role string
		fields     []string
	}{
		{"image", "reference", []string{"images", "image_urls", "image_references", "reference_images", "image"}},
		{"video", "reference", []string{"videos", "video_urls", "video_references"}},
		{"audio", audioRole, []string{"audios", "audio_urls", "audio_references"}},
	} {
		refs, present, err := seedanceQueueAliases(fields, refList, ref.fields...)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		found = true
		for _, uri := range refs {
			media = append(media, yyVideoMedia{Kind: ref.kind, Role: ref.role, URL: uri})
		}
	}
	if found {
		if _, ok := fields["media_inputs"]; ok {
			return errors.New("media_inputs conflicts with alternate URL lists")
		}
		if media == nil {
			media = []yyVideoMedia{}
		}
		fields["media_inputs"], _ = json.Marshal(media)
	}
	return nil
}

func yyCommonMediaURL(model string, m yyVideoMedia) error {
	if model == "muse-video" && m.Kind == "image" && strings.HasPrefix(strings.ToLower(m.URL), "data:") {
		header, data, ok := strings.Cut(m.URL, ",")
		if !ok || data == "" || !strings.HasSuffix(strings.ToLower(header), ";base64") {
			return errors.New("Muse images must use a base64 image data URL")
		}
		mediaType, _, err := mime.ParseMediaType(header[len("data:") : len(header)-len(";base64")])
		if err != nil || !strings.HasPrefix(strings.ToLower(mediaType), "image/") {
			return errors.New("invalid Muse image data URL")
		}
		reader := base64.NewDecoder(base64.StdEncoding, strings.NewReader(data))
		n, err := io.Copy(io.Discard, reader)
		if n == 0 || err != nil {
			return errors.New("invalid Muse base64 image reference")
		}
		return nil
	}
	u, err := url.ParseRequestURI(m.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || urlvalidator.IsBlockedHost(u.Hostname()) {
		return errors.New("each reference must use a public media URL")
	}
	if u.Scheme == "https" || (u.Scheme == "http" && (model == "magi-2" || model == "muse-video")) {
		return nil
	}
	return fmt.Errorf("unsupported %s media URL scheme", model)
}

func yyCommonMediaOperation(media []yyVideoMedia, model string, spec yyVideoSpec, info *GrokMediaRequestInfo) (string, error) {
	audios := 0
	for _, m := range media {
		switch m.Kind {
		case "image":
			if m.Role != "reference" {
				return "", errors.New("image reference role must be reference")
			}
			info.InputImageURLs = append(info.InputImageURLs, m.URL)
		case "video":
			if m.Role != "reference" {
				return "", errors.New("video reference role must be reference")
			}
			info.InputVideoURLs = append(info.InputVideoURLs, m.URL)
		case "audio":
			if m.Role != "audio_reference" && (model != "magi-2" || m.Role != "reference") {
				return "", errors.New("unsupported audio reference role")
			}
			audios++
		default:
			return "", errors.New("media_inputs.kind must be image, video or audio")
		}
		if err := yyCommonMediaURL(model, m); err != nil {
			return "", err
		}
	}
	if len(info.InputImageURLs) > spec.maxImages || len(info.InputVideoURLs) > spec.maxVideos || audios > spec.maxAudios {
		return "", fmt.Errorf("%s accepts at most %d images, %d videos and %d audios", model, spec.maxImages, spec.maxVideos, spec.maxAudios)
	}
	switch {
	case model == "magi-2" && len(media) > 0:
		return "image_to_video", nil
	case len(info.InputVideoURLs) > 0:
		return "video_to_video", nil
	case len(info.InputImageURLs) > 0:
		return "image_to_video", nil
	default:
		return "text_to_video", nil
	}
}

func validateYYCommonParameters(model, prompt string, seconds int, ratio string, options json.RawMessage, numVideos int) error {
	ratios := []string{"16:9", "9:16"}
	switch model {
	case "muse-video":
		ratios = append(ratios, "1:1", "4:3", "3:4", "3:2", "2:3", "21:9", "5:2")
		if seconds != 5 && seconds != 10 {
			return errors.New("muse-video accepts only 5 or 10 seconds")
		}
	case "muse-video-60s":
		if !slices.Contains([]int{5, 10, 15, 20, 30, 40, 50, 60}, seconds) {
			return errors.New("muse-video-60s accepts 5, 10, 15, 20, 30, 40, 50 or 60 seconds")
		}
		if refs := gjson.GetBytes(options, "referenceVideoDurations"); refs.Exists() {
			segments := refs.Array()
			if !refs.IsArray() || len(segments) != numVideos {
				return errors.New("referenceVideoDurations must match the number of reference videos")
			}
			for _, s := range segments {
				if s.Type != gjson.Number || s.Float() <= 0 || s.Float() > 120 {
					return errors.New("muse-video-60s reference video duration must be positive and at most 120 seconds")
				}
			}
		}
	case "magi-2":
		ratios = append(ratios, "1:1", "4:3", "3:4", "21:9")
		if utf8.RuneCountInString(prompt) > 20000 {
			return errors.New("magi-2 prompt must not exceed 20000 characters")
		}
	}
	if !slices.Contains(ratios, ratio) {
		return fmt.Errorf("%s aspect_ratio must be one of %s", model, strings.Join(ratios, ", "))
	}
	return nil
}
