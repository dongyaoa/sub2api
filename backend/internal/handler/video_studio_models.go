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
	features := make(map[string]videoModelFeatures, len(models))
	for _, model := range models {
		if id := c.Param("model"); id != "" && model != id {
			continue
		}
		var endpoint service.OpenAIEndpointCapability
		nativeStudio := false
		switch {
		case service.IsMuseVideoModel(model) || (service.ProviderVideoEndpoint(model) != "" && service.IsYYVideoModel(model)):
			// These names have more than one input format. Only advertise
			// bindings from the same route that would accept this key's POST.
			if h.openAIGatewayService != nil {
				endpoint, _ = h.openAIGatewayService.ResolveVideoEndpoint(c.Request.Context(), apiKey, model)
				nativeStudio = endpoint == service.OpenAIEndpointCapabilityMuseVideo || endpoint == service.OpenAIEndpointCapabilityAcrossVideo || endpoint == service.OpenAIEndpointCapabilityHaojiVideo
			}
		case service.ProviderVideoEndpoint(model) != "":
			endpoint = service.ProviderVideoEndpoint(model)
			nativeStudio = true
		case service.IsYYVideoModel(model):
			endpoint = service.OpenAIEndpointCapabilityYY2OfficialVideo
		case service.IsYYCommonVideoModel(model):
			endpoint = service.OpenAIEndpointCapabilityYY2CommonVideo
		case service.IsSeedanceQueueModel(model):
			endpoint = service.OpenAIEndpointCapabilitySeedanceQueue
		default:
			nativeStudio = true
		}
		features[model] = videoModelFeatures{Compatible: nativeStudio, Inputs: service.DescribePublicVideoInputs(model, endpoint)}
	}
	writeVideoStudioModelsList(c, apiKey.Group.Platform, models, features)
}

type videoModelFeatures struct {
	Compatible bool                             `json:"studio_compatible"`
	Inputs     *service.PublicVideoCapabilities `json:"video_capabilities,omitempty"`
}

func writeVideoStudioModelsList(c *gin.Context, platform string, models []string, features map[string]videoModelFeatures) {
	out := make([]any, 0, len(models))
	switch platform {
	case service.PlatformOpenAI:
		for _, m := range openAIModelListItems(models) {
			out = append(out, struct {
				openai.Model
				videoModelFeatures
			}{m, features[m.ID]})
		}
	case service.PlatformGrok:
		for _, m := range grokModelListItems(models) {
			out = append(out, struct {
				grokModelListItem
				videoModelFeatures
			}{m, features[m.ID]})
		}
	default:
		for _, id := range models {
			m := claude.Model{ID: id, Type: "model", DisplayName: id, CreatedAt: "2024-01-01T00:00:00Z"}
			out = append(out, struct {
				claude.Model
				videoModelFeatures
			}{m, features[id]})
		}
	}
	writeModelsListResponse(c, out)
}
