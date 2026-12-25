//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIntelligenceFingerprintOnlyPlanScheduling(t *testing.T) {
	ctx := context.Background()
	repo := &intelligenceIndependentScheduleRepository{
		// Simulate a stale due query from immediately before switching modes.
		artworkDue: []int64{3}, fingerprintDue: []int64{3},
	}
	svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
	defer svc.Stop()
	var in IntelligenceMonitorInput
	require.NoError(t, json.Unmarshal([]byte(`{
		"name":"Fingerprint only", "endpoint":"https://8.8.8.8", "api_key":"fixture-secret",
		"model":"gpt-6.3-astra", "enabled":true, "pelican_enabled":false,
		"fingerprint_enabled":true, "fingerprint_interval_seconds":300
	}`), &in))
	plan, err := svc.SavePlan(ctx, 0, 1, in)
	require.NoError(t, err)
	require.False(t, plan.PelicanEnabled)
	require.True(t, plan.FingerprintEnabled)
	require.Equal(t, 300, plan.FingerprintIntervalSeconds)
	require.Nil(t, plan.NextRunAt)
	require.Empty(t, plan.Prompt)
	plan.ID = 3
	repo.plan = plan

	_, err = svc.Enqueue(ctx, plan.ID)
	require.ErrorIs(t, err, ErrIntelligenceInvalid, "manual artwork must be blocked")
	svc.schedule()
	require.Len(t, repo.queuedRuns, 1)
	require.Equal(t, IntelligenceMonitorTestFingerprint, repo.queuedRuns[0].TestKind)
	require.Equal(t, "gpt-6.3-astra", repo.queuedRuns[0].Model)
	require.Equal(t, IntelligenceMonitorFingerprintPrompt, repo.queuedRuns[0].Prompt)
	require.True(t, repo.scheduled[0])

	on, off := true, false
	repo.plan, err = svc.SavePlan(ctx, 3, 1, IntelligenceMonitorInput{Enabled: &off})
	require.NoError(t, err)
	require.False(t, repo.plan.PelicanEnabled)
	require.True(t, repo.plan.FingerprintEnabled)
	svc.schedule()
	require.Len(t, repo.queuedRuns, 1, "global pause applies to the only selected test")
	_, err = svc.EnqueueFingerprint(ctx, plan.ID)
	require.NoError(t, err, "the selected test can still be run manually")
	require.Len(t, repo.queuedRuns, 2)
	require.False(t, repo.scheduled[1])
	require.False(t, intelligenceEnabledOnly(IntelligenceMonitorInput{Enabled: &on, PelicanEnabled: &on}))

	_, err = svc.SavePlan(ctx, 3, 1, IntelligenceMonitorInput{FingerprintEnabled: &off})
	require.ErrorIs(t, err, ErrIntelligenceInvalid, "a partial update cannot remove the last selected test")
	repo.plan, err = svc.SavePlan(ctx, 3, 1, IntelligenceMonitorInput{Enabled: &on})
	require.NoError(t, err)
	require.False(t, repo.plan.PelicanEnabled)
	svc.schedule()
	require.Len(t, repo.queuedRuns, 3)
	for _, run := range repo.queuedRuns {
		require.Equal(t, IntelligenceMonitorTestFingerprint, run.TestKind)
	}
}

func TestIntelligenceFingerprintOnlyPreservesDormantArtworkSettings(t *testing.T) {
	svc, repo := intelligencePromptFixture()
	defer svc.Stop()
	ctx := context.Background()
	on, off := true, false
	in := localIntelligenceInput()
	in.PelicanEnabled, in.FingerprintEnabled = &off, &off
	_, err := svc.SavePlan(ctx, 0, 7, in)
	require.ErrorIs(t, err, ErrIntelligenceInvalid)
	require.Nil(t, repo.saved)
	in.PelicanEnabled, in.FingerprintEnabled = nil, nil
	interval, custom := 600, "custom HTML"
	in.IntervalSeconds, in.CustomPrompt = &interval, &custom
	in.ChannelPrompts = &[]IntelligenceChannelPrompt{{AccountID: 11, Prompt: "local HTML"}}
	repo.plan, err = svc.SavePlan(ctx, 0, 7, in)
	require.NoError(t, err)
	require.True(t, repo.plan.PelicanEnabled, "the old create contract selects artwork")
	require.False(t, repo.plan.FingerprintEnabled)
	repo.plan.ID = 3
	repo.err = errors.New("channel list unavailable")
	zero := 0
	only, err := svc.SavePlan(ctx, 3, 7, IntelligenceMonitorInput{
		PelicanEnabled: &off, FingerprintEnabled: &on, IntervalSeconds: &zero,
	})
	require.NoError(t, err)
	require.Empty(t, only.Prompt)
	require.Equal(t, interval, only.IntervalSeconds)
	require.Equal(t, custom, only.CustomPrompt)
	require.Equal(t, *in.ChannelPrompts, only.ChannelPrompts)
	repo.plan = only
	run, err := svc.EnqueueFingerprint(ctx, 3)
	require.NoError(t, err)
	require.NotContains(t, run.SourceSnapshot, "channel_prompts")
	require.Equal(t, IntelligenceMonitorFingerprintPrompt, run.Prompt)
	_, err = svc.SavePlan(ctx, 3, 7, IntelligenceMonitorInput{PelicanEnabled: &on})
	require.ErrorIs(t, err, repo.err, "restoring artwork must revalidate the configured channels")
	repo.err = nil
	both, err := svc.SavePlan(ctx, 3, 7, IntelligenceMonitorInput{PelicanEnabled: &on})
	require.NoError(t, err)
	require.True(t, both.FingerprintEnabled && both.PelicanEnabled)
	require.Equal(t, custom, both.Prompt)
	require.Equal(t, *in.ChannelPrompts, both.ChannelPrompts)
}

func TestIntelligenceFingerprintOnlySummaryIgnoresOldArtwork(t *testing.T) {
	now := time.Now()
	repo := &fingerprintBatchedRepository{
		intelligenceTestRepository: intelligenceTestRepository{plan: &IntelligenceMonitorPlan{
			ID: 3, Name: "Fingerprint", SourceType: "external", FingerprintEnabled: true,
		}},
		data: &IntelligenceMonitorPlanListData{
			Runs:            map[int64][]*IntelligenceMonitorRun{3: {{ID: 20, Status: "succeeded", CreatedAt: now, SourceName: "Old drawing"}}},
			FingerprintRuns: map[int64][]*IntelligenceMonitorRun{3: {{ID: 19, Status: "succeeded", CreatedAt: now.Add(-time.Minute), SourceName: "Fingerprint"}}},
		},
	}
	svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
	defer svc.Stop()
	plans, err := svc.ListPlans(context.Background())
	require.NoError(t, err)
	require.Len(t, plans, 1)
	require.Nil(t, plans[0].LatestRun)
	require.Empty(t, plans[0].RecentRuns)
	require.Equal(t, "Fingerprint", plans[0].SourceName)
	require.Equal(t, int64(19), plans[0].FingerprintLatestRun.ID)
	require.Len(t, plans[0].FingerprintRecentRuns, 1)
}
