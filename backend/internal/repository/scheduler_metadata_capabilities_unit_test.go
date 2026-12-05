//go:build unit

package repository

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestYYOfficialVideoAccountRefreshRepairsLegacySchedulerMetadata(t *testing.T) {
	ctx := context.Background()
	cache := newSchedulerCacheUnit(t)
	bucket := service.SchedulerBucket{GroupID: 73, Platform: service.PlatformOpenAI, Mode: service.SchedulerModeSingle}
	account := service.Account{ID: 42, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey,
		Status: service.StatusActive, Schedulable: true, GroupIDs: []int64{73}, Credentials: map[string]any{
			"base_url": "https://video-relay.example/v1", "openai_capabilities": []string{"yy2_official_video"},
		}}
	token, err := cache.CaptureBucketWriteToken(ctx, bucket)
	require.NoError(t, err)
	_, err = cache.SetSnapshotAndReturnAccountIDs(ctx, bucket, token, []service.Account{account})
	require.NoError(t, err)
	// A pre-capability projection can disagree with the full credential for
	// the same ID. Reproduce that state without changing the full cache row.
	legacy := buildSchedulerMetadataAccount(account)
	delete(legacy.Credentials, "openai_capabilities")
	encoded, err := json.Marshal(legacy)
	require.NoError(t, err)
	require.NoError(t, cache.rdb.Set(ctx, schedulerAccountMetaKey("42"), encoded, 0).Err())
	getCandidate := func() service.Account {
		t.Helper()
		candidates, hit, err := cache.GetSnapshotValues(ctx, bucket)
		require.NoError(t, err)
		require.True(t, hit)
		require.Len(t, candidates, 1)
		return candidates[0]
	}
	stale := getCandidate()
	require.False(t, stale.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))
	full, err := cache.GetAccount(ctx, account.ID)
	require.NoError(t, err)
	require.True(t, full.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))
	// Normal account saves compare and refresh both payloads; they also
	// invalidate an already-decoded candidate even if the full row is unchanged.
	require.NoError(t, cache.SetAccount(ctx, &account))
	fresh := getCandidate()
	require.True(t, fresh.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))
	require.False(t, fresh.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2CommonVideo))
}

// buildSchedulerMetadataAccount 是调度候选的唯一投影出口，openAIAccountSkipReason
// 按 SupportsOpenAIEndpointCapability 判 capability_mismatch。Seedance 分支直接读
// credentials.openai_capabilities 且不走「未配置即放行」，所以该键一旦被裁掉，
// Seedance 账号在选号阶段必然被剔除，而 /v1/models 走 DB 全量仍会列出模型。
func TestSchedulerMetadataKeepsOpenAICapabilities(t *testing.T) {
	account := service.Account{
		ID:       1,
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":             "sk-test",
			"base_url":            "https://relay.example.com/api/v3",
			"openai_capabilities": []string{"seedance"},
		},
	}

	projected := buildSchedulerMetadataAccount(account)

	require.Equal(t, []string{"seedance"}, projected.Credentials["openai_capabilities"])
	require.Equal(t, "https://relay.example.com/api/v3", projected.Credentials["base_url"])
	require.True(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedance))
	require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))

	account.Credentials["openai_capabilities"] = []any{"seedance_queue"}
	account.Credentials["base_url"] = "https://relay.example.com/v1"
	projected = buildSchedulerMetadataAccount(account)
	require.True(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))
	require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedance))

	account.Credentials["openai_capabilities"] = []any{"yy2_official_video"}
	yy2 := buildSchedulerMetadataAccount(account)
	require.True(t, yy2.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))
	require.False(t, yy2.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))
	require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))
	require.False(t, yy2.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2CommonVideo))
	account.Credentials["openai_capabilities"] = []any{"yy2_common_video"}
	common := buildSchedulerMetadataAccount(account)
	require.True(t, common.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2CommonVideo))
	require.False(t, common.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilityYY2OfficialVideo))

	for _, baseURL := range []string{"", "https://api.openai.com/v1"} {
		projected.Credentials["base_url"] = baseURL
		require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))
	}
	projected.Credentials["base_url"] = "https://relay.example.com/v1"
	projected.Type = service.AccountTypeOAuth
	require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))
	projected.Type = service.AccountTypeAPIKey
	projected.Platform = service.PlatformGemini
	require.False(t, projected.SupportsOpenAIEndpointCapability(service.OpenAIEndpointCapabilitySeedanceQueue))
}

func TestSchedulerMetadataDropsUnlistedCredentials(t *testing.T) {
	account := service.Account{
		ID:       2,
		Platform: service.PlatformOpenAI,
		Type:     service.AccountTypeAPIKey,
		Credentials: map[string]any{
			"api_key":             "sk-test",
			"base_url":            "https://relay.example.com/api/v3",
			"openai_capabilities": []string{"seedance"},
			"model_mapping":       map[string]string{"seedance-2-5": "doubao-seedance-2-5-260628"},
			"unlisted_secret":     "drop-me",
		},
	}

	projected := buildSchedulerMetadataAccount(account)

	require.Equal(t, map[string]string{"seedance-2-5": "doubao-seedance-2-5-260628"}, projected.Credentials["model_mapping"])
	require.NotContains(t, projected.Credentials, "unlisted_secret")
}
