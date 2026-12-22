//go:build unit

package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type channelMonitorGroupRateEncryptor struct{}

func (channelMonitorGroupRateEncryptor) Encrypt(value string) (string, error) {
	return "encrypted:" + value, nil
}

func (channelMonitorGroupRateEncryptor) Decrypt(value string) (string, error) {
	return strings.TrimPrefix(value, "encrypted:"), nil
}

type monitorCardRepo struct {
	monitorDisplayOrderRepoStub
	cacheBatches [][]int64
	cacheErr     error
	models       map[int64][]string
}

func (r *monitorCardRepo) GroupCacheRates(_ context.Context, ids []int64) (map[int64]float64, error) {
	r.cacheBatches = append(r.cacheBatches, ids)
	if r.cacheErr != nil {
		return nil, r.cacheErr
	}
	return map[int64]float64{7: 0.54, 9: 0}, nil
}

func (r *monitorCardRepo) ComputeAvailabilityForMonitors(context.Context, []int64, int) (map[int64][]*ChannelMonitorAvailability, error) {
	return map[int64][]*ChannelMonitorAvailability{
		1: {{Model: "gemini-pro", TotalChecks: 2, AvailabilityPct: 50}, {Model: "gemini-flash", TotalChecks: 1, AvailabilityPct: 0}},
	}, nil
}

func (r *monitorCardRepo) ListRecentHistoryForMonitors(_ context.Context, models map[int64][]string, limit int) (ChannelMonitorTimelines, error) {
	r.timelineLimit = limit
	r.models = models
	return ChannelMonitorTimelines{
		1: {"gemini-pro": {{Status: "operational"}}, "gemini-flash": {{Status: "failed"}}},
	}, nil
}

func TestChannelMonitorListUserViewGroupCacheAndModelHistory(t *testing.T) {
	repo := &monitorCardRepo{}
	repo.monitors = []*ChannelMonitor{
		{ID: 1, Provider: MonitorProviderGemini, PrimaryModel: "gemini-pro", ExtraModels: []string{"gemini-flash", "gemini-new"}, APIKey: "encrypted:local-key", ResolvedGroupID: 42},
		{ID: 2, Provider: MonitorProviderOpenAI, PrimaryModel: "gpt", ExtraModels: []string{"codex"}, ResolvedGroupID: 9},
		{ID: 3, Provider: MonitorProviderGemini, PrimaryModel: "gemini-pro", ResolvedGroupID: 7},
		{ID: 4, Provider: MonitorProviderOpenAI, PrimaryModel: "external"},
	}
	svc := NewChannelMonitorService(repo, channelMonitorGroupRateEncryptor{})
	svc.SetAPIKeyGroupResolver(&channelMonitorGroupRateResolverStub{groups: map[string]ChannelMonitorAPIKeyGroup{
		"local-key": {ID: 7, Name: "Standard", RateMultiplier: 1, ModelPricing: []ChannelModelPricing{{Models: []string{"gemini-*"}, BillingMode: BillingModePerRequest}}},
	}})
	ctx := context.Background()
	views, err := svc.listUserView(ctx, true)
	require.NoError(t, err)
	require.Equal(t, map[int64][]string{1: {"gemini-pro", "gemini-flash", "gemini-new"}, 2: {"gpt"}, 3: {"gemini-pro"}, 4: {"external"}}, repo.models)
	require.Equal(t, 45, repo.timelineLimit)
	require.Equal(t, "per_request", views[0].GroupBillingMode)
	require.Equal(t, 0.54, *views[0].GroupCacheRate)
	require.Zero(t, *views[1].GroupCacheRate)
	require.Nil(t, views[3].GroupCacheRate)
	require.True(t, views[0].Availability7dHasData)
	require.False(t, views[1].Availability7dHasData)
	require.Equal(t, "operational", views[0].Timeline[0].Status)
	require.Equal(t, "failed", views[0].ExtraModels[0].Timeline[0].Status)
	require.Zero(t, *views[0].ExtraModels[0].Availability7d)
	require.Nil(t, views[0].ExtraModels[1].Availability7d)
	require.Empty(t, views[0].ExtraModels[1].Timeline)
	require.Nil(t, views[1].ExtraModels[0].Timeline)

	require.Equal(t, 0.54, svc.monitorGroupCacheRates(ctx, repo.monitors)[7])
	require.Equal(t, [][]int64{{7, 9}}, repo.cacheBatches)
	repo.monitors[1].ResolvedGroupID = 16
	repo.cacheErr = errors.New("usage statistics unavailable")
	views, err = svc.listUserView(ctx, true)
	require.NoError(t, err)
	require.Nil(t, views[0].GroupCacheRate)
	require.Equal(t, "operational", views[0].Timeline[0].Status)
	require.Nil(t, svc.monitorGroupCacheRates(ctx, repo.monitors))
	require.Equal(t, [][]int64{{7, 9}, {7, 16}}, repo.cacheBatches)
}

func TestChannelMonitorCacheRateVisibility(t *testing.T) {
	ctx := context.Background()
	repo := &monitorCardRepo{}
	repo.monitors = []*ChannelMonitor{
		{ID: 1, Provider: MonitorProviderOpenAI, PrimaryModel: "gpt", ResolvedGroupID: 7},
	}
	svc := NewChannelMonitorService(repo, nil)
	runtime := ChannelMonitorRuntime{Enabled: true, Mode: ChannelMonitorModeV1, UseLegacyUI: true, ShowCacheRate: true}

	// A hidden metric must not start a query, even on a cold cache.
	views, _, err := svc.ListUserViewForRuntime(ctx, runtime)
	require.NoError(t, err)
	require.Nil(t, views[0].GroupCacheRate)
	require.Empty(t, repo.cacheBatches)
	runtime.UseLegacyUI = false
	runtime.ShowCacheRate = false
	views, _, err = svc.ListUserViewForRuntime(ctx, runtime)
	require.NoError(t, err)
	require.Nil(t, views[0].GroupCacheRate)
	require.Empty(t, repo.cacheBatches)

	// Switching back on uses normal aggregation. Cached values must not leak
	// through the default service entry point when a toggle changes.
	runtime.ShowCacheRate = true
	views, _, err = svc.ListUserViewForRuntime(ctx, runtime)
	require.NoError(t, err)
	require.Equal(t, 0.54, *views[0].GroupCacheRate)
	require.Equal(t, [][]int64{{7}}, repo.cacheBatches)
	runtime.UseLegacyUI = true
	svc.SetRuntimeReader(channelMonitorRuntimeStub{rt: runtime})
	views, err = svc.ListUserView(ctx)
	require.NoError(t, err)
	require.Nil(t, views[0].GroupCacheRate)
}

func TestChannelMonitorGroupBillingModeRequiresConsistentMatchingPrices(t *testing.T) {
	m := &ChannelMonitor{PrimaryModel: "gemini-pro", ExtraModels: []string{"gemini-flash"}}
	m.GroupModelPricing = []ChannelModelPricing{{Models: []string{"gemini-pro"}, BillingMode: BillingModePerRequest}}
	require.Empty(t, monitorGroupBillingMode(m))
	m.GroupModelPricing = append(m.GroupModelPricing, ChannelModelPricing{Models: []string{"gemini-*"}, BillingMode: BillingModeToken})
	require.Equal(t, "mixed", monitorGroupBillingMode(m))
}

func TestChannelMonitorModelDetailAvailabilitySamplesByWindow(t *testing.T) {
	m := &ChannelMonitor{PrimaryModel: "pro", ExtraModels: []string{"flash"}}
	models := mergeModelDetails(m, nil, map[int]map[string]*ChannelMonitorAvailability{
		7:  {"pro": {TotalChecks: 1}},
		15: {"pro": {TotalChecks: 2, AvailabilityPct: 50}},
		30: {"pro": {TotalChecks: 2, AvailabilityPct: 50}, "flash": {TotalChecks: 1}},
	})
	require.True(t, models[0].Availability7dHasData)
	require.Zero(t, models[0].Availability7d)
	require.True(t, models[0].Availability15dHasData)
	require.True(t, models[0].Availability30dHasData)
	require.False(t, models[1].Availability7dHasData)
	require.False(t, models[1].Availability15dHasData)
	require.True(t, models[1].Availability30dHasData)
	require.Zero(t, models[1].Availability30d)
}

type channelMonitorGroupRateResolverStub struct {
	groups map[string]ChannelMonitorAPIKeyGroup
	keys   []string
}

func (r *channelMonitorGroupRateResolverStub) ResolveByKeys(
	_ context.Context,
	keys []string,
) (map[string]ChannelMonitorAPIKeyGroup, error) {
	r.keys = append([]string(nil), keys...)
	return r.groups, nil
}

func TestHydrateMonitorGroupsFromAPIKeysResolvesExistingMonitorWithoutGroupName(t *testing.T) {
	fallbackRate := 0.8
	monitors := []*ChannelMonitor{
		{ID: 1, APIKey: "encrypted:local-key"},
		{ID: 2, APIKey: "encrypted:external-key", GroupName: "fallback", GroupRateMultiplier: &fallbackRate},
		{ID: 3, APIKey: "encrypted:local-key"},
	}
	resolver := &channelMonitorGroupRateResolverStub{groups: map[string]ChannelMonitorAPIKeyGroup{
		"local-key": {Name: "standard", RateMultiplier: 0.35},
	}}
	svc := NewChannelMonitorService(nil, channelMonitorGroupRateEncryptor{})
	svc.SetAPIKeyGroupResolver(resolver)

	svc.hydrateMonitorGroupsFromAPIKeys(context.Background(), monitors)

	require.ElementsMatch(t, []string{"local-key", "external-key"}, resolver.keys)
	for _, index := range []int{0, 2} {
		require.Equal(t, "standard", monitors[index].GroupName)
		require.NotNil(t, monitors[index].GroupRateMultiplier)
		require.InDelta(t, 0.35, *monitors[index].GroupRateMultiplier, 1e-12)
	}
	require.Equal(t, "fallback", monitors[1].GroupName)
	require.Equal(t, &fallbackRate, monitors[1].GroupRateMultiplier)
}
