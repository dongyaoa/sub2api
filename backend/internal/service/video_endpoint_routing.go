package service

import (
	"context"
	"net/url"
	"strings"
)

// The client-visible model may exist on more than one upstream API. Select its
// wire protocol before parsing the request and keep that choice through quoting,
// reservation, scheduling and durable submission.
type videoEndpointContextKey struct{}

func WithVideoEndpoint(ctx context.Context, capability OpenAIEndpointCapability) context.Context {
	return context.WithValue(ctx, videoEndpointContextKey{}, capability)
}

func IsManagedVideoModel(model string) bool {
	return ProviderVideoEndpoint(model) != "" || IsSeedanceQueueModel(model) || IsYYVideoModel(model) || IsYYCommonVideoModel(model)
}

func videoUpstreamHost(account *Account) string {
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeAPIKey {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(account.GetCredential("base_url")))
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

func upstreamVideoHostCapability(host string, capability OpenAIEndpointCapability) (supported, known bool) {
	switch host {
	case "haoji.io", "api.haoji.io":
		return capability == OpenAIEndpointCapabilityHaojiVideo, true
	case "across.fyi", "api.across.fyi":
		return capability == OpenAIEndpointCapabilityAcrossVideo, true
	case "api.yy2img.ai":
		return capability == OpenAIEndpointCapabilityYY2OfficialVideo || capability == OpenAIEndpointCapabilityYY2CommonVideo, true
	case "ai-proxy.niaotv.art":
		return capability == OpenAIEndpointCapabilitySeedanceQueue, true
	default:
		return false, false
	}
}

func yyVideoModelEndpoint(model string) OpenAIEndpointCapability {
	if IsYYVideoModel(model) {
		return OpenAIEndpointCapabilityYY2OfficialVideo
	}
	if IsYYCommonVideoModel(model) {
		return OpenAIEndpointCapabilityYY2CommonVideo
	}
	return ""
}

func videoTaskProvider(capability OpenAIEndpointCapability) string {
	switch capability {
	case OpenAIEndpointCapabilityHaojiVideo:
		return haojiVideoProvider
	case OpenAIEndpointCapabilityAcrossVideo:
		return acrossVideoProvider
	case OpenAIEndpointCapabilityYY2OfficialVideo:
		return yyVideoProvider
	case OpenAIEndpointCapabilityYY2CommonVideo:
		return yyCommonTaskProvider
	default:
		return ""
	}
}

func videoAccountEndpoint(account *Account, model string) OpenAIEndpointCapability {
	if endpoint := ProviderVideoEndpoint(model); endpoint != "" && account.SupportsOpenAIEndpointCapability(endpoint) {
		return endpoint
	}
	if yy := yyVideoModelEndpoint(model); yy != "" && account.SupportsOpenAIEndpointCapability(yy) {
		return yy
	}
	if IsSeedanceQueueModel(model) && account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilitySeedanceQueue) {
		return OpenAIEndpointCapabilitySeedanceQueue
	}
	if IsMuseVideoModel(model) && SupportsMuseVideoAccount(account) {
		return OpenAIEndpointCapabilityMuseVideo
	}
	return ""
}

func videoEndpointAcceptsTariff(endpoint OpenAIEndpointCapability, model string, price *ResolvedPricing) bool {
	if price == nil {
		return false
	}
	var labels []string
	switch endpoint {
	case OpenAIEndpointCapabilitySeedanceQueue:
		if price.Mode != BillingModePerRequest {
			return false
		}
		labels = []string{VideoBillingResolution720P}
	case OpenAIEndpointCapabilityMuseVideo:
		if price.Mode != BillingModeVideo && price.Mode != BillingModePerRequest {
			return false
		}
		labels = []string{"auto"}
	default:
		mode, tiers := videoTaskTariff(endpoint, model)
		if price.Mode != mode {
			return false
		}
		labels = tiers
	}
	for _, label := range labels {
		if hasVideoRequestTierPrice(price, label) {
			return true
		}
	}
	return false
}

func (s *OpenAIGatewayService) ResolveVideoEndpoint(ctx context.Context, key *APIKey, model string) (OpenAIEndpointCapability, error) {
	model = strings.TrimSpace(model)
	if !IsManagedVideoModel(model) {
		return "", nil
	}
	if key == nil || key.Group == nil || !key.Group.ModelAllowlist.Allows(model) {
		return "", ErrVideoStudioModelNotAllowed
	}
	if chosen, ok := ctx.Value(videoEndpointContextKey{}).(OpenAIEndpointCapability); ok && chosen != "" {
		return chosen, nil
	}
	if s == nil || key.GroupID == nil || (s.accountRepo == nil && s.schedulerSnapshot == nil) {
		return "", ErrNoAvailableAccounts
	}
	routingModel := s.ResolveVideoStudioRoutingModel(ctx, key.GroupID, model)
	billingModel, _, err := s.ResolveVideoStudioModels(ctx, key, model)
	if err != nil {
		return "", err
	}
	card := s.resolveOpenAIChannelPricing(ctx, billingModel, key)
	accounts, err := s.listSchedulableAccounts(ctx, key.GroupID, PlatformOpenAI)
	if err != nil {
		return "", err
	}
	var selected OpenAIEndpointCapability
	bestPriority, bestID := 0, int64(0)
	priced := false
	preferred := ProviderVideoEndpoint(model)
	for i := range accounts {
		account := &accounts[i]
		if !account.IsSchedulableForModelWithContext(ctx, routingModel) || !account.IsModelSupported(routingModel) {
			continue
		}
		capability := videoAccountEndpoint(account, model)
		if capability == "" || (capability != OpenAIEndpointCapabilityMuseVideo && account.GetMappedModel(routingModel) != model) {
			continue
		}
		matches := videoEndpointAcceptsTariff(capability, model, card)
		// Prefer the current protocol when a legacy account advertises the same
		// name and tariff. Account priority still orders peers of one protocol.
		better := account.Priority < bestPriority || (account.Priority == bestPriority && account.ID < bestID)
		if preferred != "" && capability != selected && (capability == preferred || selected == preferred) {
			better = capability == preferred
		}
		if selected == "" || (matches && !priced) || (matches == priced && better) {
			selected, bestPriority, bestID, priced = capability, account.Priority, account.ID, matches
		}
	}
	if selected == "" {
		return "", ErrNoAvailableAccounts
	}
	return selected, nil
}

func (s *OpenAIGatewayService) videoPricingEndpoint(ctx context.Context, key *APIKey, model string) (OpenAIEndpointCapability, error) {
	if cap, ok := ctx.Value(videoEndpointContextKey{}).(OpenAIEndpointCapability); ok && cap != "" {
		return cap, nil
	}
	if s != nil && (s.accountRepo != nil || s.schedulerSnapshot != nil) {
		return s.ResolveVideoEndpoint(ctx, key, model)
	}
	// A pricing-only service has no pool. Preserve its supplied pricing policy.
	if key != nil && key.Group != nil {
		switch key.Group.VideoProvider {
		case GroupVideoProviderYY2Official:
			return OpenAIEndpointCapabilityYY2OfficialVideo, nil
		case GroupVideoProviderYY2Common:
			return OpenAIEndpointCapabilityYY2CommonVideo, nil
		}
	}
	if IsSeedanceQueueModel(model) {
		return OpenAIEndpointCapabilitySeedanceQueue, nil
	}
	return ProviderVideoEndpoint(model), nil
}
