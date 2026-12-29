//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelMonitorProbeGenericScheduling(t *testing.T) {
	const model = "claude-fable-5-1"
	f := newLoadAwareRestrictionFixture(t, false, map[string]int64{"sticky": 1}, map[string][]int64{model: {1}})
	probe := withMonitorProbeExclusions(f.ctx, f.groupID, []int64{1})

	// Both the sticky session and the model route point to the excluded account.
	selected, err := f.svc.SelectAccountWithLoadAwareness(probe, &f.groupID, "sticky", model, nil, "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, selected.Account.ID)
	selected.ReleaseFunc()

	failed := map[int64]struct{}{2: {}}
	selected, err = f.svc.SelectAccountWithLoadAwareness(probe, &f.groupID, "", model, failed, "", 0)
	require.ErrorIs(t, err, ErrNoAvailableAccounts)
	require.Nil(t, selected)
	require.Equal(t, map[int64]struct{}{2: {}}, failed)

	selected, err = f.svc.SelectAccountWithLoadAwareness(f.ctx, &f.groupID, "", model, failed, "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, selected.Account.ID)
	selected.ReleaseFunc()
}

func TestChannelMonitorProbeExclusionsStayInGroup(t *testing.T) {
	f := newLoadAwareRestrictionFixture(t, false, nil, nil)
	groups := f.svc.groupRepo.(*mockGroupRepoForGateway).groups
	fallback := f.groupID + 1
	groups[f.groupID].ClaudeCodeOnly = true
	groups[f.groupID].FallbackGroupID = &fallback
	groups[fallback] = &Group{ID: fallback, Platform: PlatformAnthropic, Status: StatusActive, Hydrated: true}

	probe := withMonitorProbeExclusions(f.ctx, f.groupID, []int64{1, 2})
	selected, err := f.svc.SelectAccountWithLoadAwareness(probe, &f.groupID, "", "claude-fable-5-1", nil, "", 0)
	require.NoError(t, err)
	require.EqualValues(t, 1, selected.Account.ID)
	selected.ReleaseFunc()
}

func TestChannelMonitorProbeOpenAIScheduling(t *testing.T) {
	for _, advanced := range []bool{false, true} {
		t.Run(map[bool]string{false: "legacy", true: "advanced"}[advanced], func(t *testing.T) {
			resetOpenAIAdvancedSchedulerSettingCacheForTest()
			t.Cleanup(resetOpenAIAdvancedSchedulerSettingCacheForTest)
			groupID := int64(38100)
			accounts := newLegacySchedulerDecisionTestAccounts(groupID, true)
			svc := newOpenAICompactionSchedulerTestService(accounts, advanced)
			ctx := context.Background()
			require.NoError(t, svc.BindStickySession(ctx, &groupID, "sticky", accounts[0].ID))
			probe := withMonitorProbeExclusions(ctx, groupID, []int64{accounts[0].ID})

			selected, _, err := svc.SelectAccountWithSchedulerForCapability(probe, &groupID, "", "sticky", "gpt-5.1", nil,
				OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true)
			require.NoError(t, err)
			require.Equal(t, accounts[1].ID, selected.Account.ID)
			releaseLegacySchedulerDecisionSelection(selected)

			failed := map[int64]struct{}{accounts[1].ID: {}}
			selected, _, err = svc.SelectAccountWithSchedulerForCapability(probe, &groupID, "", "", "gpt-5.1", failed,
				OpenAIUpstreamTransportAny, OpenAIEndpointCapabilityChatCompletions, false, false, true)
			require.ErrorIs(t, err, ErrNoAvailableAccounts)
			require.Nil(t, selected)
			require.NotContains(t, failed, accounts[0].ID)
		})
	}
}
