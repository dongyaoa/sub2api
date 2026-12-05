package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOfficialVideoCapabilityDiagnostic(t *testing.T) {
	capability := OpenAIEndpointCapabilityYY2OfficialVideo
	for _, tc := range []struct {
		name, accountType, base, enabled, reason string
	}{
		{"wrong credential type", AccountTypeOAuth, "https://relay.example/v1", string(capability), "video_account_type_mismatch"},
		{"missing origin", AccountTypeAPIKey, "", string(capability), "video_base_url_missing"},
		{"default OpenAI origin", AccountTypeAPIKey, "https://api.openai.com/v1", string(capability), "video_base_url_not_custom"},
		{"only the other video route enabled", AccountTypeAPIKey, "https://relay.example/v1", string(OpenAIEndpointCapabilityYY2CommonVideo), "video_endpoint_not_enabled"},
		{"eligible", AccountTypeAPIKey, "https://relay.example/v1", string(capability), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{Platform: PlatformOpenAI, Type: tc.accountType,
				Credentials: map[string]any{"base_url": tc.base, openAIEndpointCapabilitiesCredentialKey: []string{tc.enabled}}}
			reason, applicable := a.configuredVideoCapabilityReason(capability)
			require.True(t, applicable)
			require.Equal(t, tc.reason, reason)
			require.Equal(t, tc.reason == "", a.SupportsOpenAIEndpointCapability(capability))
			if tc.reason != "" {
				require.Equal(t, tc.reason, a.schedulerCapabilityMismatchReason(capability))
			}
			require.Equal(t, "capability_mismatch", a.schedulerCapabilityMismatchReason(OpenAIEndpointCapabilityChatCompletions))
		})
	}
}
