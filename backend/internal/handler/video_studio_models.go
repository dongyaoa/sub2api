package handler

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *GatewayHandler) videoStudioModels(c *gin.Context, apiKey *service.APIKey) {
	if apiKey == nil || apiKey.Group == nil {
		writeOpenAIModelsError(c, http.StatusUnauthorized, "authentication_error", "API key group is required")
		return
	}
	switch apiKey.Group.Platform {
	case service.PlatformOpenAI, service.PlatformGrok, service.PlatformGemini, service.PlatformComposite:
	default:
		writeOpenAIModelsError(c, http.StatusBadRequest, "invalid_request_error", "Videos API is not supported for this platform")
		return
	}
	if h == nil || h.gatewayService == nil {
		writeOpenAIModelsError(c, http.StatusServiceUnavailable, "api_error", "Video model catalog is unavailable")
		return
	}
	models, err := h.gatewayService.VideoStudioModels(c.Request.Context(), apiKey.Group)
	if err != nil {
		writeOpenAIModelsError(c, http.StatusServiceUnavailable, "api_error", "Unable to list video models")
		return
	}
	c.Header("Cache-Control", "no-store")
	compatible := make(map[string]bool, len(models))
	for _, model := range models {
		switch {
		case service.IsMuseVideoModel(model):
			if h.openAIGatewayService != nil {
				protocol, err := h.openAIGatewayService.ResolveVideoEndpoint(c.Request.Context(), apiKey, model)
				compatible[model] = err == nil && protocol == service.OpenAIEndpointCapabilityMuseVideo
			}
		case service.IsYYVideoModel(model) || service.IsYYCommonVideoModel(model) || service.IsSeedanceQueueModel(model):
			compatible[model] = false
		default:
			compatible[model] = true
		}
	}
	writeVideoStudioModelsList(c, apiKey.Group.Platform, models, compatible)
}

func writeVideoStudioModelsList(c *gin.Context, platform string, models []string, compatible map[string]bool) {
	out := make([]any, 0, len(models))
	switch platform {
	case service.PlatformOpenAI:
		for _, m := range openAIModelListItems(models) {
			out = append(out, struct {
				openai.Model
				Compatible bool `json:"studio_compatible"`
			}{m, compatible[m.ID]})
		}
	case service.PlatformGrok:
		for _, m := range grokModelListItems(models) {
			out = append(out, struct {
				grokModelListItem
				Compatible bool `json:"studio_compatible"`
			}{m, compatible[m.ID]})
		}
	default:
		for _, id := range models {
			m := claude.Model{ID: id, Type: "model", DisplayName: id, CreatedAt: "2024-01-01T00:00:00Z"}
			out = append(out, struct {
				claude.Model
				Compatible bool `json:"studio_compatible"`
			}{m, compatible[id]})
		}
	}
	writeModelsListResponse(c, out)
}
