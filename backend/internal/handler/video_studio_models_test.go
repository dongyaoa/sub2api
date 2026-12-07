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
				writeVideoStudioModelsList(c, platform, ids, map[string]videoModelFeatures{"muse-video": {Compatible: true}, "magi-2": {}})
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

func TestVideoStudioSingleModelDescribesURLReferences(t *testing.T) {
	group := &service.Group{ID: 79, Platform: service.PlatformOpenAI}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {
		{ID: 5, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{
			"base_url": "https://api.yy2img.ai", "model_mapping": map[string]any{"magi-2": "magi-2", "seedance-2.5-flash": "seedance-2.5-flash"},
		}},
	}}})
	for _, tc := range []struct {
		model, videoOperation string
		frame                 bool
	}{
		{"magi-2", "image_to_video", false}, {"seedance-2.5-flash", "video_to_video", true},
	} {
		t.Run(tc.model, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Params = gin.Params{{Key: "model", Value: tc.model}}
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/models/"+tc.model+"?video_studio=1", nil)
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: group, GroupID: &group.ID})
			h.Models(c)
			require.Equal(t, http.StatusOK, w.Code, w.Body.String())
			var out struct {
				ID               string                          `json:"id"`
				StudioCompatible bool                            `json:"studio_compatible"`
				Capabilities     service.PublicVideoCapabilities `json:"video_capabilities"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
			require.Equal(t, tc.model, out.ID)
			require.False(t, out.StudioCompatible)
			require.False(t, out.Capabilities.FileUpload)
			require.Equal(t, "video.v1", out.Capabilities.RequestFormat)
			require.Equal(t, "text_to_video", out.Capabilities.Inputs["text"].Operation)
			require.Equal(t, "media_inputs[].url", out.Capabilities.Inputs["reference_video"].Field)
			require.Equal(t, tc.videoOperation, out.Capabilities.Inputs["reference_video"].Operation)
			audio := out.Capabilities.Inputs["reference_audio"]
			if tc.model == "seedance-2.5-flash" {
				require.True(t, audio.OmitOperationWhenUsedAlone)
				require.Empty(t, audio.Operation)
				require.Equal(t, []string{"720p"}, audio.VerifiedResolutions)
				require.Equal(t, "audio_reference", audio.Role)
			} else {
				require.False(t, audio.OmitOperationWhenUsedAlone)
				require.Equal(t, "image_to_video", audio.Operation)
				require.Empty(t, audio.VerifiedResolutions)
			}
			_, found := out.Capabilities.Inputs["first_frame"]
			require.Equal(t, tc.frame, found)
			require.NotContains(t, w.Body.String(), "yy2img")
		})
	}
}
