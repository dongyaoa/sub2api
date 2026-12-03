package service

import (
	"fmt"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
)

func yyCommonPricingLabels(model string) []string {
	switch model {
	case "muse-video":
		return []string{"5s", "10s"}
	case "muse-video-60s":
		return []string{"5s", "10s", "15s", "20s", "30s", "40s", "50s", "60s"}
	case "magi-2":
		return []string{"standard", "premium"}
	default:
		return nil
	}
}

// YYCommonVideoPricingTier uses the canonical, validated submission, never
// the returned clip length. A 5s Muse request can produce a 10s clip.
func YYCommonVideoPricingTier(model string, payload []byte) string {
	value := gjson.GetBytes(payload, "duration_seconds")
	seconds := value.Int()
	if value.Type != gjson.Number || seconds <= 0 || float64(seconds) != value.Float() {
		return ""
	}
	if model != "magi-2" {
		label := fmt.Sprintf("%ds", seconds)
		if slices.Contains(yyCommonPricingLabels(model), label) {
			return label
		}
		return ""
	}
	if seconds < 4 || seconds > 25 {
		return ""
	}
	if seconds >= 13 {
		return "premium"
	}
	// YY lists a higher rate for HTTP media or more than three video/audio
	// references. Its public price text leaves mixed media ambiguous. This
	// group's selling policy counts the combined video + audio references.
	clips := 0
	for _, media := range gjson.GetBytes(payload, "media_inputs").Array() {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(media.Get("url").String())), "http://") {
			return "premium"
		}
		switch media.Get("kind").String() {
		case "audio", "video":
			clips++
		}
	}
	if clips > 3 {
		return "premium"
	}
	return "standard"
}
