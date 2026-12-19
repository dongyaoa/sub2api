package service

import (
	"context"
	"regexp"
	"sort"
	"strings"
)

var imageStudioVideoNamePattern = regexp.MustCompile(`(^|[-_./ ])(videos?|veo|sora|seedance|t2v|i2v)($|[-_./ ]|[0-9])`)

// ImageStudioCapabilities describes optional image operations independently of
// the public model name. Omit it for models using the platform defaults.
type ImageStudioCapabilities struct {
	Resolutions  []string `json:"resolutions,omitempty"`
	AspectRatios []string `json:"aspect_ratios,omitempty"`
	MaxLayers    int      `json:"max_layers,omitempty"`
	SVGLayering  bool     `json:"svg_layering,omitempty"`
	MaskEditing  bool     `json:"mask_editing,omitempty"`
	*GPTImageCapabilities
}

type GPTImageCapabilities struct {
	TransparentBackground bool `json:"transparent_background"`
	GIF                   bool `json:"gif"`
}

// Only offer options shared by all routes for an alias. In particular, a
// mixture of GPT Image 2.5 and 2.6 can request transparency but not animation.
func gptImageProfileForTargets(model string, targets []string) *ImageStudioCapabilities {
	if len(targets) == 0 {
		targets = []string{model}
	}
	options := &GPTImageCapabilities{TransparentBackground: true, GIF: true}
	for _, target := range targets {
		id := strings.ToLower(imageStudioModelID(target))
		if isGPTImage26Model(id) {
			continue
		}
		options.GIF = false
		if id != "gpt-image-2.5" && !strings.HasPrefix(id, "gpt-image-2.5-") {
			options.TransparentBackground = false
			break
		}
	}
	return &ImageStudioCapabilities{GPTImageCapabilities: options}
}

// ImageStudioModel is a model whose image capability is known from account
// mappings, its public name, or a model-level image pricing card.
type ImageStudioModel struct {
	ID              string                   `json:"id"`
	Object          string                   `json:"object"`
	DisplayName     string                   `json:"display_name"`
	ImageGeneration bool                     `json:"image_generation"`
	Capabilities    *ImageStudioCapabilities `json:"image_capabilities,omitempty"`
}

// ImageStudioModels deliberately has its own catalog rules: an explicit group
// allowlist may introduce an upstream alias that is newer than our defaults.
// Ordinary /v1/models clients retain their existing intersection behavior.
func (s *GatewayService) ImageStudioModels(ctx context.Context, group *Group, platform string, defaults []string) ([]ImageStudioModel, error) {
	models := make([]ImageStudioModel, 0)
	if s == nil || s.accountRepo == nil || group == nil {
		return models, nil
	}
	accounts, err := s.accountRepo.ListSchedulableByGroupID(ctx, group.ID)
	if err != nil {
		return nil, err
	}

	candidates := make(map[string]struct{})
	eligibleAccounts := make([]*Account, 0, len(accounts))
	add := func(model string) {
		model = imageStudioModelID(model)
		if model != "" && !strings.Contains(model, "*") {
			candidates[model] = struct{}{}
		}
	}
	hasUnmappedAccount := false
	for i := range accounts {
		account := &accounts[i]
		if account.Platform != platform && !mixedListingAccountAllowed(platform, account) {
			continue
		}
		eligibleAccounts = append(eligibleAccounts, account)
		mapping := account.GetModelMapping()
		if len(mapping) == 0 || account.IsOpenAIPassthroughEnabled() {
			hasUnmappedAccount = true
		}
		for alias := range mapping {
			if account.Platform != platform && !mixedListingModelAllowed(platform, alias) {
				continue
			}
			add(alias)
		}
		// Account model sync saves the upstream catalog here. Reading the saved
		// catalog avoids making the workbench depend on a live upstream GET.
		if snapshot := account.GetUpstreamModelMetadataSnapshot(); snapshot != nil {
			for id := range snapshot.Models {
				id = imageStudioModelID(id)
				if account.IsModelSupported(id) && (account.Platform == platform || mixedListingModelAllowed(platform, id)) {
					add(id)
				}
			}
		} else if platform == PlatformGemini && len(mapping) == 0 {
			for _, id := range defaultGeminiImageModels(account) {
				add(id)
			}
		}
	}
	if len(candidates) == 0 || hasUnmappedAccount {
		for _, model := range defaults {
			add(model)
		}
	}
	if group.ModelAllowlistEnabled() {
		for _, model := range group.ModelAllowlist.Models {
			// Wildcards describe permission, not an upstream model ID.
			add(model)
		}
	}

	source := make([]string, 0, len(candidates))
	for model := range candidates {
		source = append(source, model)
	}
	sort.Strings(source)
	if group.ModelAllowlistEnabled() {
		allowlist := group.ModelAllowlist
		allowlist.Models = make([]string, len(group.ModelAllowlist.Models))
		for i, model := range group.ModelAllowlist.Models {
			allowlist.Models[i] = imageStudioModelID(model)
		}
		source = allowlist.FilterForListing(source)
	}
	for _, id := range source {
		channelTarget, allowed := s.imageStudioChannelModel(ctx, group.ID, id)
		if !allowed || s.imageStudioVideoModel(ctx, group, id) || s.imageStudioVideoModel(ctx, group, channelTarget) {
			continue
		}
		isImage := imageStudioModelName(id) || s.imageStudioImagePricing(ctx, group, id) ||
			imageStudioModelName(channelTarget) || s.imageStudioImagePricing(ctx, group, channelTarget)
		isVideo := false
		var targets []string
		for _, account := range eligibleAccounts {
			if target, matched := account.ResolveMappedModel(channelTarget); matched {
				// A video target must win over an image-looking alias or price card.
				if s.imageStudioVideoModel(ctx, group, target) {
					isVideo = true
					break
				}
				isImage = isImage || imageStudioModelName(target) || s.imageStudioImagePricing(ctx, group, target)
				targets = append(targets, target)
			} else if platform == PlatformOpenAI && account.IsModelSupported(channelTarget) {
				targets = append(targets, channelTarget)
			}
		}
		if isImage && !isVideo {
			var profile *ImageStudioCapabilities
			if platform == PlatformGemini {
				profile = geminiImageProfileForTargets(channelTarget, targets)
			} else if platform == PlatformOpenAI && IsGPTImageGenerationModel(id) {
				profile = gptImageProfileForTargets(channelTarget, targets)
			}
			models = append(models, ImageStudioModel{ID: id, Object: "model", DisplayName: id, ImageGeneration: true, Capabilities: profile})
		}
	}
	return models, nil
}

// Resolve just one alias for pricing or submission without rebuilding the full
// model catalog or looking up prices for unrelated models.
func (s *GatewayService) ImageStudioProfile(ctx context.Context, group *Group, model string) (*ImageStudioCapabilities, error) {
	if s == nil || group == nil || group.Platform != PlatformGemini {
		return nil, nil
	}
	target, allowed := s.imageStudioChannelModel(ctx, group.ID, model)
	if !allowed || !group.ModelAllowlist.Allows(model) {
		return nil, ErrImageStudioModelNotAllowed
	}
	if profile := GeminiImageCapabilities(target); profile != nil || s.accountRepo == nil {
		return profile, nil
	}
	accounts, err := s.accountRepo.ListSchedulableByGroupID(ctx, group.ID)
	if err != nil {
		return nil, err
	}
	var targets []string
	for i := range accounts {
		account := &accounts[i]
		if account.Platform != PlatformGemini && !mixedListingAccountAllowed(PlatformGemini, account) {
			continue
		}
		if mapped, ok := account.ResolveMappedModel(target); ok {
			targets = append(targets, mapped)
		}
	}
	return geminiImageProfileForTargets(target, targets), nil
}

func (s *GatewayService) imageStudioChannelModel(ctx context.Context, groupID int64, id string) (string, bool) {
	channelService := s.channelService
	if channelService == nil && s.resolver != nil {
		channelService = s.resolver.channelService
	}
	if channelService == nil {
		return id, true
	}
	mapping := channelService.ResolveChannelMapping(ctx, groupID, id)
	billingModel := billingModelForRestriction(mapping.BillingModelSource, id, mapping.MappedModel)
	if billingModel != "" && channelService.IsModelRestricted(ctx, groupID, billingModel) {
		return "", false
	}
	return mapping.MappedModel, true
}

func (s *GatewayService) imageStudioImagePricing(ctx context.Context, group *Group, id string) bool {
	if s.resolver == nil {
		return false
	}
	pricing := s.resolver.ResolveImagePricing(ctx, PricingInput{Model: id, GroupID: &group.ID, Group: group})
	// Per-request billing is also used by video and text models. Only an
	// explicit image card proves an otherwise unknown alias has image output;
	// per-request image models remain discoverable by their name or mapping.
	return pricing != nil && pricing.Mode == BillingModeImage
}

func (s *GatewayService) imageStudioVideoModel(ctx context.Context, group *Group, id string) bool {
	model := strings.ToLower(imageStudioModelID(id))
	if IsGeminiOmniVideoModel(model) || IsMuseVideoModel(model) || isVideoStudioGrokModel(model) ||
		imageStudioVideoNamePattern.MatchString(model) {
		return true
	}
	if s.resolver == nil {
		return false
	}
	pricing := s.resolver.ResolveImagePricing(ctx, PricingInput{Model: id, GroupID: &group.ID, Group: group})
	return pricing != nil && pricing.Mode == BillingModeVideo
}

func imageStudioModelID(model string) string {
	return strings.TrimPrefix(strings.TrimSpace(model), "models/")
}

func imageStudioModelName(model string) bool {
	model = strings.ToLower(imageStudioModelID(model))
	return strings.Contains(model, "image") || strings.Contains(model, "nano-banana") ||
		strings.Contains(model, "nanobanana") || strings.Contains(model, "nano_banana")
}
