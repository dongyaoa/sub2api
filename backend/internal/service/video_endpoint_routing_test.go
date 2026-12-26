package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVideoEndpointRoutingUsesActualAccountOriginAndSaleCard(t *testing.T) {
	const groupID int64 = 2
	ctx := context.Background()
	key := &APIKey{ID: 1, UserID: 1, GroupID: i64p(groupID), Group: &Group{ID: groupID, Platform: PlatformOpenAI, RateMultiplier: 1}}
	newAccount := func(id int64, host string, priority int, models ...string) Account {
		mapping := map[string]any{}
		for _, model := range models {
			mapping[model] = model
		}
		return Account{ID: id, GroupIDs: []int64{groupID}, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
			Status: StatusActive, Schedulable: true, Priority: priority, Concurrency: 1, Credentials: map[string]any{
				"api_key": "mock", "base_url": host, "model_mapping": mapping}}
	}
	yy := newAccount(2, "https://api.yy2img.ai/v1", 2, "minimax-h3", "seedance-2.5", "muse-video", "seedance-2.0-fast")
	haoji := newAccount(6, "https://haoji.io/v1", 3, "seedance-2.0-fast")
	tide := newAccount(1, "https://ai-proxy.niaotv.art", 1, "seedance-2.5")
	native := newAccount(3, "https://native-muse.example/v1", 3, "muse-video")
	decoy := newAccount(4, "https://api.yy2img.ai.evil.example", 0, "minimax-h3")
	foreign := newAccount(5, "https://api.yy2img.ai", 0, "kling-v4.0")
	foreign.GroupIDs = []int64{9}
	accounts := []Account{yy, tide, native, decoy, foreign, haoji}
	svc := newOpenAICompactionSchedulerTestService(accounts, true)
	svc.accountRepo = schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: accounts}}
	price := 0.06
	newCard := func(model string, mode BillingMode, label string) {
		svc.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, model, price)
		svc.billingService = svc.resolver.billingService
		card := svc.resolver.channelService.cache.Load().(*channelCache).pricingByGroupModel[channelModelKey{groupID: groupID, model: model}]
		card.BillingMode, card.PerRequestPrice = mode, nil
		card.Intervals = []PricingInterval{{TierLabel: label, PerRequestPrice: &price}}
	}
	newCard("minimax-h3", BillingModeVideo, "768p")
	endpoint, err := svc.ResolveVideoEndpoint(ctx, key, "minimax-h3")
	require.NoError(t, err)
	require.Equal(t, OpenAIEndpointCapabilityYY2OfficialVideo, endpoint)
	quote, err := svc.VideoStudioPricing(ctx, key, "minimax-h3")
	require.NoError(t, err)
	require.InDelta(t, price, quote.Tiers["768p"].UnitPrice, 1e-9)
	selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", "minimax-h3", nil, OpenAIUpstreamTransportHTTPSSE, endpoint, false, false, false, PlatformOpenAI)
	require.NoError(t, err)
	require.Equal(t, yy.ID, selection.Account.ID)
	if selection.ReleaseFunc != nil {
		selection.ReleaseFunc()
	}
	_, err = svc.ResolveVideoEndpoint(ctx, key, "kling-v4.0")
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	for _, tc := range []struct {
		model    string
		mode     BillingMode
		label    string
		expected OpenAIEndpointCapability
	}{
		{"seedance-2.5", BillingModeVideo, "720p", OpenAIEndpointCapabilityYY2OfficialVideo},
		{"seedance-2.5", BillingModePerRequest, "720p", OpenAIEndpointCapabilitySeedanceQueue},
		{"seedance-2.0-fast", BillingModePerRequest, "480p", OpenAIEndpointCapabilityHaojiVideo},
		{"seedance-2.0-fast", BillingModeVideo, "480p", OpenAIEndpointCapabilityYY2OfficialVideo},
		{"muse-video", BillingModePerRequest, "5s", OpenAIEndpointCapabilityYY2CommonVideo},
		{"muse-video", BillingModeVideo, "auto", OpenAIEndpointCapabilityMuseVideo},
	} {
		newCard(tc.model, tc.mode, tc.label)
		got, err := svc.ResolveVideoEndpoint(ctx, key, tc.model)
		require.NoError(t, err)
		require.Equal(t, tc.expected, got)
	}
	require.False(t, decoy.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityYY2OfficialVideo))
	capability, err := svc.ResolveVideoEndpoint(ctx, key, "gpt-4o")
	require.NoError(t, err)
	require.Empty(t, capability)
}
