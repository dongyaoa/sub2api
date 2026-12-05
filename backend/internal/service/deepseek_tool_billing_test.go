package service

import (
	"context"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestDeepSeekToolBilling(t *testing.T) {
	for _, tc := range []struct {
		tool           string
		units          float64
		listCost       float64
		discountedCost float64
		tier           string
	}{
		{"search", 1, 0.005, 0.0015, "calls=1"},
		{"fetch", 1, 0.005, 0.0015, "calls=1"},
		{"fetch", 0, 0, 0, "calls=0"},
		{"ocr", 3, 3 * 0.0015, 3 * 0.00045, "pages=3"},
		{"tts", 120, 120 * 300.0 / 1e6, 120 * 90.0 / 1e6, "characters=120"},
		{"asr", 13, 13 * 0.78 / 3600, 13 * 0.234 / 3600, "seconds=13"},
	} {
		t.Run(tc.tool, func(t *testing.T) {
			logs := &openAIRecordUsageLogRepoStub{inserted: true}
			charges := &openAIRecordUsageBillingRepoStub{}
			svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(logs, charges,
				&openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			group := &Group{ID: 3, Platform: PlatformDeepseek, RateMultiplier: 0.3,
				PeakRateEnabled: true, PeakStart: "00:00", PeakEnd: "23:59", PeakRateMultiplier: 5}
			var subscription *UserSubscription
			if tc.tool == "ocr" {
				group.SubscriptionType = SubscriptionTypeSubscription
				subscription = &UserSubscription{ID: 6}
			}
			key := &APIKey{ID: 2, GroupID: &group.ID, Group: group, User: &User{ID: 1}, Quota: 100}
			usage := &DeepSeekToolUsage{Tool: tc.tool, Units: tc.units}
			model := "deepseek-tools-" + tc.tool
			ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "reused-client-id")
			estimate, priced := svc.EstimateInflightReservation(ctx, key, InflightEstimateRequest{
				Model: model, Kind: InflightEstimateDeepSeekTool, DeepSeekToolUsage: usage,
			})
			require.True(t, priced)
			require.InDelta(t, tc.discountedCost, estimate, 1e-12)
			err := svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
				Result: &OpenAIForwardResult{RequestID: "deepseek_tool:test", Model: model, DeepSeekToolUsage: usage},
				APIKey: key, User: key.User, Account: &Account{ID: 4, Platform: PlatformDeepseek},
				APIKeyService: &openAIRecordUsageAPIKeyQuotaStub{}, Subscription: subscription,
			})
			require.NoError(t, err)
			require.Equal(t, 1, charges.calls)
			require.Equal(t, "deepseek_tool:test", charges.lastCmd.RequestID)
			if subscription != nil {
				require.Zero(t, charges.lastCmd.BalanceCost)
				require.InDelta(t, estimate, charges.lastCmd.SubscriptionCost, 1e-12)
			} else {
				require.InDelta(t, estimate, charges.lastCmd.BalanceCost, 1e-12)
				require.Zero(t, charges.lastCmd.SubscriptionCost)
			}
			require.InDelta(t, estimate, charges.lastCmd.APIKeyQuotaCost, 1e-12)
			require.Equal(t, model, logs.lastLog.Model)
			require.Equal(t, string(BillingModePerRequest), *logs.lastLog.BillingMode)
			require.Equal(t, tc.tier, *logs.lastLog.BillingTier)
			require.Equal(t, 0.3, logs.lastLog.RateMultiplier)
			require.InDelta(t, tc.listCost, logs.lastLog.TotalCost, 1e-12)
			require.InDelta(t, tc.discountedCost, logs.lastLog.ActualCost, 1e-12)
			require.Zero(t, logs.lastLog.TotalTokens())
		})
	}
}

func TestDeepSeekToolPriceCardAndMeterValidation(t *testing.T) {
	billing := &BillingService{}
	ctx := context.Background()
	price := 0.4
	key := &APIKey{Group: &Group{ModelPricing: []ChannelModelPricing{{
		Models: []string{"deepseek-tools-asr"}, BillingMode: BillingModePerRequest, PerRequestPrice: &price,
	}}}}
	usage := &DeepSeekToolUsage{Tool: "asr", Units: 180}
	cost, err := billing.calculateDeepSeekToolCost(ctx, nil, key, usage, 1.5)
	require.NoError(t, err)
	require.InDelta(t, 0.03, cost.ActualCost, 1e-12)
	price = 0
	cost, err = billing.calculateDeepSeekToolCost(ctx, nil, key, usage, 1.5)
	require.NoError(t, err)
	require.Zero(t, cost.ActualCost, "an explicit zero-priced card remains free")
	key.Group.ModelPricing[0].PerRequestPrice = nil
	cost, err = billing.calculateDeepSeekToolCost(ctx, nil, key, usage, 1)
	require.NoError(t, err)
	require.InDelta(t, 0.78/20, cost.ActualCost, 1e-12)
	for _, invalid := range []*DeepSeekToolUsage{
		nil, {Tool: "other", Units: 1}, {Tool: "asr", Units: 0},
		{Tool: "tts", Units: 0.5}, {Tool: "asr", Units: math.Inf(1)}, {Tool: "fetch", Units: 2},
	} {
		_, err := billing.calculateDeepSeekToolCost(ctx, nil, key, invalid, 1)
		require.Error(t, err)
	}
	for _, tool := range []string{"search", "fetch", "ocr"} {
		cost, err := billing.calculateDeepSeekToolCost(ctx, nil, key, &DeepSeekToolUsage{Tool: tool}, 1)
		require.NoError(t, err)
		require.Zero(t, cost.ActualCost)
	}
}
