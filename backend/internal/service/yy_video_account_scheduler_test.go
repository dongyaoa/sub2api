package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestYYOfficialVideoSelectsBoundAccountAfterSnapshotRecheck(t *testing.T) {
	const groupID int64 = 481
	const model = "kling-v4.0"
	accounts := []Account{
		{ID: 1, Priority: 1}, // snapshot still claims official; DB has switched to common
		{ID: 2, Priority: 2}, // same model, different capability
		{ID: 3, Priority: 3}, // same capability, other group (stale snapshot membership)
		{ID: 4, Priority: 4}, // official, but explicitly allows a different model
		{ID: 5, Priority: 5}, // eligible
	}
	for i := range accounts {
		a := &accounts[i]
		a.Platform, a.Type, a.Status = PlatformOpenAI, AccountTypeAPIKey, StatusActive
		a.Schedulable, a.Concurrency, a.GroupIDs = true, 3, []int64{groupID}
		a.Credentials = map[string]any{"api_key": "mock", "base_url": "https://video-relay.example/v1",
			"openai_capabilities": []any{string(OpenAIEndpointCapabilityYY2OfficialVideo)}}
	}
	accounts[1].Credentials["openai_capabilities"] = []any{string(OpenAIEndpointCapabilityYY2CommonVideo)}
	accounts[3].Credentials["model_mapping"] = map[string]any{"seedance-2.0": "seedance-2.0"}
	accounts[4].Credentials = map[string]any{"api_key": "mock", "base_url": "https://api.yy2img.ai/v1"}
	// The full DB record has changed since candidate publication.
	fresh := append([]Account(nil), accounts...)
	fresh[0].Credentials = accounts[1].Credentials
	fresh[2].GroupIDs = []int64{groupID + 1}
	for _, tc := range []struct {
		name            string
		advanced, batch bool
	}{
		{"legacy", false, false}, {"load_batch", false, true}, {"advanced", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			svc := newOpenAICompactionSchedulerTestService(fresh, tc.advanced)
			svc.cfg.Gateway.Scheduling.LoadBatchEnabled = tc.batch
			cache := &openAISnapshotCacheStub{accountsByID: map[int64]*Account{}}
			for i := range accounts {
				cache.snapshotAccounts = append(cache.snapshotAccounts, &accounts[i])
				cache.accountsByID[accounts[i].ID] = &accounts[i]
			}
			svc.schedulerSnapshot = NewSchedulerSnapshotService(cache, nil, svc.accountRepo, nil, svc.cfg)
			ctx := WithOpenAIProfitControlSuppressed(context.Background())
			selection, _, err := svc.SelectAccountWithSchedulerForCapability(ctx, i64p(groupID), "", "", model, nil, OpenAIUpstreamTransportHTTPSSE, OpenAIEndpointCapabilityYY2OfficialVideo, false, false, false, PlatformOpenAI)
			require.NoError(t, err)
			require.NotNil(t, selection)
			require.Equal(t, int64(5), selection.Account.ID)
			if selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			_, _, err = svc.SelectAccountWithSchedulerForCapability(ctx, i64p(groupID), "", "", model, map[int64]struct{}{5: {}}, OpenAIUpstreamTransportHTTPSSE, OpenAIEndpointCapabilityYY2OfficialVideo, false, false, false, PlatformOpenAI)
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
		})
	}
}
