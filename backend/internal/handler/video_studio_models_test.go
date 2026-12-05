package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestVideoStudioCatalogCompatibilityPreservesModelDetails(t *testing.T) {
	ids := []string{"muse-video", "magi-2"}
	for _, platform := range []string{service.PlatformOpenAI, service.PlatformComposite, service.PlatformGrok, service.PlatformGemini} {
		t.Run(platform, func(t *testing.T) {
			decode := func(render func(*gin.Context)) []map[string]any {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				render(c)
				var result struct{ Data []map[string]any }
				require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
				return result.Data
			}
			original := decode(func(c *gin.Context) { writeModelsList(c, platform, ids) })
			studio := decode(func(c *gin.Context) {
				writeVideoStudioModelsList(c, platform, ids, map[string]bool{"muse-video": true, "magi-2": false})
			})
			for i, item := range studio {
				require.Equal(t, i == 0, item["studio_compatible"])
				delete(item, "studio_compatible")
				require.Equal(t, original[i], item)
			}
		})
	}
}

func TestGatewayModelsVideoStudioBypassesCodexManifest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{ID: 41, Platform: service.PlatformOpenAI}
	group.CodexModelsManifestConfig.Enabled = true
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {
		{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{
			"base_url": "https://muse.example", "model_mapping": map[string]any{"muse-video": "muse-video"},
		}},
	}}})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models?video_studio=1", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: group})
	h.Models(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"id":"muse-video"`)
	require.NotContains(t, rec.Body.String(), "gpt-")
}

func TestGatewayModelsVideoStudioRecognizesExistingGeminiKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{ID: 42, Platform: service.PlatformGemini}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {
		{ID: 2, Platform: service.PlatformGemini, Type: service.AccountTypeAPIKey, Credentials: map[string]any{
			"base_url": "https://omni.example/v1beta", "model_mapping": map[string]any{"gemini-omni-1.2-flash": "gemini-omni-1.2-flash"},
		}},
	}}})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models?video_studio=1", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: group})
	h.Models(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Contains(t, rec.Body.String(), `"id":"gemini-omni-1.2-flash"`)
}
