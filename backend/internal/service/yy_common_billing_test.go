//go:build unit

package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestYYCommonVideoPricingUsesValidatedDurationAndMaterial(t *testing.T) {
	for _, sec := range []int{5, 10, 15, 20, 30, 40, 50, 60} {
		body := []byte(fmt.Sprintf(`{"duration_seconds":%d}`, sec))
		require.Equal(t, fmt.Sprintf("%ds", sec), YYCommonVideoPricingTier("muse-video-60s", body))
		if sec <= 10 {
			require.Equal(t, fmt.Sprintf("%ds", sec), YYCommonVideoPricingTier("muse-video", body))
		} else {
			require.Empty(t, YYCommonVideoPricingTier("muse-video", body))
		}
	}
	require.Empty(t, YYCommonVideoPricingTier("muse-video-60s", []byte(`{"duration_seconds":21}`)))
	type media map[string]string
	for _, tc := range []struct {
		seconds   int
		clips     []string
		url, tier string
	}{
		{4, nil, "https://example.org/image", "standard"},
		{12, []string{"audio", "video", "audio"}, "https://example.org/ref", "standard"},
		{12, []string{"audio", "video", "audio", "video"}, "https://example.org/ref", "premium"},
		{12, []string{"image"}, "http://example.org/image", "premium"},
		{13, nil, "", "premium"},
		{25, []string{"audio", "audio", "audio", "audio"}, "https://example.org/ref", "premium"},
		{26, nil, "", ""},
	} {
		var inputs []media
		for _, kind := range tc.clips {
			inputs = append(inputs, media{"kind": kind, "url": tc.url})
		}
		body, err := json.Marshal(map[string]any{"duration_seconds": tc.seconds, "media_inputs": inputs})
		require.NoError(t, err)
		require.Equal(t, tc.tier, YYCommonVideoPricingTier("magi-2", body))
	}
}

func TestYYCommonVideoSettlementUsesAcceptedTierOnce(t *testing.T) {
	for _, tc := range []struct {
		model, tier, resolution string
		seconds                 int
		price                   float64
	}{
		{"muse-video", "5s", "720p", 5, 0.20},
		{"muse-video-60s", "60s", "720p", 60, 2.24},
		{"magi-2", "premium", "1080p", 13, 3.10},
	} {
		t.Run(tc.model, func(t *testing.T) {
			ctx := context.Background()
			const groupID int64 = 1273
			usage := &openAIRecordUsageLogRepoStub{inserted: true}
			billing := &openAIRecordUsageBillingRepoStub{}
			gateway := newOpenAIRecordUsageServiceWithBillingRepoForTest(usage, billing, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			account := seedanceTestAccount()
			account.Credentials["base_url"] = "https://api.yy2img.ai"
			delete(account.Credentials, "openai_capabilities")
			delete(account.Credentials, "model_mapping")
			account.Status, account.Schedulable, account.GroupIDs = StatusActive, true, []int64{groupID}
			gateway.accountRepo = schedulerGroupAwareOpenAIAccountRepo{schedulerTestOpenAIAccountRepo{accounts: []Account{*account}}}
			gateway.resolver = newOpenAIImageChannelPricingResolverForTest(t, groupID, tc.model, tc.price)
			cache := gateway.resolver.channelService.cache.Load().(*channelCache)
			card := cache.pricingByGroupModel[channelModelKey{groupID: groupID, model: tc.model}]
			card.BillingMode, card.PerRequestPrice = BillingModePerRequest, nil
			card.Intervals = []PricingInterval{{TierLabel: tc.tier, PerRequestPrice: &tc.price}}
			key := &APIKey{ID: 2, UserID: 1, User: &User{ID: 1}, GroupID: i64p(groupID), Group: &Group{ID: groupID, Platform: PlatformOpenAI, VideoProvider: GroupVideoProviderYY2Common, RateMultiplier: 2}}
			quote, err := gateway.VideoStudioPricing(ctx, key, tc.model)
			require.NoError(t, err)
			require.Equal(t, BillingModePerRequest, quote.BillingMode)
			require.Len(t, quote.Tiers, 1)
			require.Equal(t, tc.price*2, quote.Tiers[tc.tier].UnitPrice)
			key.Group.VideoProvider = GroupVideoProviderYY2Official
			resolved, err := gateway.VideoStudioPricing(ctx, key, tc.model)
			require.NoError(t, err)
			require.Equal(t, quote.BillingMode, resolved.BillingMode, "legacy group policy cannot override the account's protocol")
			key.Group.VideoProvider = GroupVideoProviderYY2Common
			payload := []byte(fmt.Sprintf(`{"model":%q,"resolution":%q,"duration_seconds":%d,"aspect_ratio":"16:9","prompt":"test"}`, tc.model, tc.resolution, tc.seconds))
			est, priced := gateway.EstimateInflightReservation(ctx, key, InflightEstimateRequest{Kind: InflightEstimateVideo, Model: tc.model, VideoDurationSeconds: tc.seconds, VideoResolution: tc.resolution, VideoPricingTier: YYCommonVideoPricingTier(tc.model, payload)})
			require.True(t, priced)
			require.InDelta(t, 2*tc.price, est, 1e-9)
			up := &grokMediaContentUpstreamStub{responses: []*http.Response{
				grokMediaContentStatusResponse(`{"id":"job","status":"queued"}`),
				grokMediaContentStatusResponse(`{"id":"job","status":"completed","output_seconds":10,"progress":100}`),
			}}
			gateway.httpUpstream = up
			store := &seedanceWorkerStore{due: make(chan *SeedanceQueueTask, 1), done: make(chan *SeedanceQueueTask, 1)}
			worker := NewSeedanceQueueTasks(store, gateway, &APIKeyService{apiKeyRepo: &seedanceQueueKeyRepo{key: key}}, nil)
			task, err := worker.Submit(WithVideoEndpoint(ctx, OpenAIEndpointCapabilityYY2CommonVideo), key, account, nil, tc.model, tc.model, tc.model, payload, "replay")
			require.NoError(t, err)
			require.Equal(t, tc.tier, task.PricingTier)
			require.Equal(t, yyCommonTaskProvider, task.Provider)
			require.InDelta(t, est, task.ReservedCost, 1e-9)
			delete(cache.pricingByGroupModel, channelModelKey{groupID: groupID, model: tc.model})
			key.Group.RateMultiplier = 9
			worker.Start()
			defer worker.Stop()
			select {
			case task = <-store.done:
			case <-time.After(3 * time.Second):
				t.Fatal("worker did not finish")
			}
			require.Equal(t, "charged", task.BillingState)
			require.Empty(t, task.DurationSource, "per-task tariffs require no output measurement")
			require.Len(t, up.requests, 2, "no MP4 probe is needed for fixed-price models")
			require.Equal(t, 1, billing.calls)
			require.InDelta(t, est, billing.lastCmd.BalanceCost, 1e-9)
			require.Equal(t, tc.resolution, *usage.lastLog.VideoResolution)
			require.Equal(t, tc.seconds, *usage.lastLog.VideoDurationSeconds)
			require.Equal(t, string(BillingModePerRequest), *usage.lastLog.BillingMode)
		})
	}
}
