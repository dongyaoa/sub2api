//go:build unit

package service

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// The rendered chapter and the public Markdown download share these examples.
// Check them against the real protocol parsers without submitting paid jobs.
func TestPublicVideoGuideRequests(t *testing.T) {
	path := filepath.Join("..", "..", "..", "frontend", "public", "docs", "video-api.md")
	source, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("frontend guide is not included in this build context")
	}
	require.NoError(t, err)
	_, chapter, ok := strings.Cut(strings.ReplaceAll(string(source), "\r\n", "\n"), "\n## 视频分组参数\n")
	require.True(t, ok, "missing video parameter chapter")
	chapter, _, _ = strings.Cut(chapter, "\n## ")
	examples := regexp.MustCompile("(?ms)^```json\n(.+?)\n```$").FindAllStringSubmatch(chapter, -1)
	covered := make(map[string]bool)
	var upgrade bool
	for _, example := range examples {
		body := []byte(example[1])
		require.True(t, gjson.ValidBytes(body))
		model := gjson.GetBytes(body, "model").String()
		info, payload, err := ParseProviderVideoRequest(ProviderVideoEndpoint(model), model, "application/json", body)
		require.NoError(t, err, "example for %q", model)
		require.Equal(t, model, info.Model)
		require.NotEmpty(t, info.Resolution, model)
		if id := gjson.GetBytes(body, "draft_task_id").String(); id != "" {
			require.Equal(t, "kling-4.5", model)
			require.True(t, strings.HasPrefix(id, ProviderVideoTaskPrefix))
			require.Equal(t, id, gjson.GetBytes(payload, "draft_task_id").String())
			upgrade = true
			continue
		}
		require.Positive(t, info.DurationSeconds, model)
		covered[model] = true
	}
	require.True(t, upgrade, "missing preview upgrade example")
	for model := range haojiVideoSpecs {
		require.True(t, covered[model], "missing example for %s", model)
	}
	for model := range acrossVideoSpecs {
		require.True(t, covered[model], "missing example for %s", model)
	}
}
