package service

import (
	"net/url"
	"slices"
	"strings"
)

const (
	GeminiSVGLayering = "SVG_LAYERING"
	banana3Model      = "gemini-nano-banana-3"
	banana3Legacy8K   = "gemini-nano-banana-3-8k"
)

// ImageStudioCapabilities describes optional image operations independently of
// the public model name. Omit it for models using the platform defaults.
type ImageStudioCapabilities struct {
	Resolutions  []string `json:"resolutions"`
	AspectRatios []string `json:"aspect_ratios"`
	MaxLayers    int      `json:"max_layers,omitempty"`
	SVGLayering  bool     `json:"svg_layering,omitempty"`
	MaskEditing  bool     `json:"mask_editing,omitempty"`
}

var banana3Ratios = []string{"1:1", "16:9", "9:16", "4:3", "3:4", "3:2", "2:3", "4:5", "5:4", "21:9", "8:1"}

var geminiImageProfiles = map[string]*ImageStudioCapabilities{
	banana3Model: {
		Resolutions: []string{"1K", "2K", "4K", "8K"}, AspectRatios: banana3Ratios,
		MaxLayers: 6, SVGLayering: true, MaskEditing: true,
	},
	banana3Legacy8K: {Resolutions: []string{"8K"}, AspectRatios: banana3Ratios},
}

// Only used before the first model sync, on accounts without explicit mappings.
func defaultGeminiImageModels(account *Account) []string {
	if account.Platform != PlatformGemini || account.Type != AccountTypeAPIKey {
		return nil
	}
	u, err := url.Parse(account.GetGeminiBaseURL(""))
	if err == nil && strings.EqualFold(u.Hostname(), "router.yy2img.ai") {
		return []string{banana3Model}
	}
	return nil
}

// Do not advertise an operation when two accounts map the same alias to
// different capabilities. A retry could otherwise switch to an incompatible model.
func geminiImageProfileForTargets(model string, targets []string) *ImageStudioCapabilities {
	if len(targets) == 0 {
		return GeminiImageCapabilities(model)
	}
	profile := GeminiImageCapabilities(targets[0])
	for _, target := range targets[1:] {
		if profile != GeminiImageCapabilities(target) {
			return nil
		}
	}
	return profile
}

// GeminiImageCapabilities prefers the resolved upstream target to an alias.
func GeminiImageCapabilities(models ...string) *ImageStudioCapabilities {
	for _, model := range models {
		if profile := geminiImageProfiles[imageStudioModelID(strings.ToLower(model))]; profile != nil {
			return profile
		}
	}
	return nil
}

func (p *ImageStudioCapabilities) DefaultSize() string {
	if p != nil && len(p.Resolutions) == 1 {
		return p.Resolutions[0]
	}
	return ImageBillingSize2K
}

func (p *ImageStudioCapabilities) SupportsSize(size string) bool {
	return p != nil && slices.Contains(p.Resolutions, size)
}
