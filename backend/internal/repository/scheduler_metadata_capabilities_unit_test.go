//go:build unit

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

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
