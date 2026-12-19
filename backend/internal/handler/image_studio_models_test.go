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

func TestGatewayModelsImageStudioQueryIncludesNewAllowlistedImageModel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	group := &service.Group{ID: 41, Platform: service.PlatformGemini, ModelAllowlist: service.GroupModelAllowlist{
		Enabled: true, Models: []string{"gemini-nano-banana-2.1", "gemini-3.5-flash"},
	}}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {
		{ID: 1, Platform: service.PlatformGemini},
	}}})
	for _, tt := range []struct {
		query string
		ids   []string
	}{
		{"?image_studio=1", []string{"gemini-nano-banana-2.1"}},
		{"", []string{"gemini-3.5-flash"}},
	} {
		t.Run(tt.query, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodGet, "/v1/models"+tt.query, nil)
			c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: group})
			h.Models(c)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var response struct {
				Object string `json:"object"`
				Data   []struct {
					ID              string `json:"id"`
					ImageGeneration bool   `json:"image_generation"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
			require.Equal(t, "list", response.Object)
			ids := make([]string, 0, len(response.Data))
			for _, model := range response.Data {
				ids = append(ids, model.ID)
				require.Equal(t, tt.query != "", model.ImageGeneration)
			}
			require.Equal(t, tt.ids, ids)
		})
	}
}

func TestImageStudioGPTOutputCapabilitiesFollowMappedModels(t *testing.T) {
	group := &service.Group{ID: 42, Platform: service.PlatformOpenAI}
	h := newGatewayModelsHandlerForTest(&gatewayModelsAccountRepoStub{byGroup: map[int64][]service.Account{group.ID: {
		{ID: 1, Platform: service.PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{
			"gpt-image-2":         "gpt-image-2",
			"gpt-image-2.5-flare": "gpt-image-2.5-flare",
			"gpt-image-art":       "gpt-image-2.6-sunburst",
			"gpt-image-2.6-flare": "gpt-image-2.6-flare",
		}}},
		{ID: 2, Platform: service.PlatformOpenAI, Credentials: map[string]any{"model_mapping": map[string]any{
			"gpt-image-2.6-flare": "gpt-image-2.5-sunburst",
		}}},
	}}})
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/v1/models?image_studio=1", nil)
	c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{Group: group})
	h.Models(c)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var response struct {
		Data []struct {
			ID           string          `json:"id"`
			Capabilities map[string]bool `json:"image_capabilities"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	options := map[string]map[string]bool{}
	for _, model := range response.Data {
		options[model.ID] = model.Capabilities
	}
	require.Equal(t, map[string]map[string]bool{
		"gpt-image-2":         {"transparent_background": false, "gif": false},
		"gpt-image-2.5-flare": {"transparent_background": true, "gif": false},
		"gpt-image-art":       {"transparent_background": true, "gif": true},
		"gpt-image-2.6-flare": {"transparent_background": true, "gif": false},
	}, options)
}
