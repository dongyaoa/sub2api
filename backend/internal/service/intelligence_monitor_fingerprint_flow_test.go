//go:build unit

package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestIntelligenceFingerprintIsOptInAndQueuesWithoutGenerating(t *testing.T) {
	repo := &intelligenceTestRepository{plan: &IntelligenceMonitorPlan{PelicanEnabled: true, ID: 3, Name: "Plan", SourceType: "external", Endpoint: "https://8.8.8.8", APIKeyEncrypted: "encrypted:secret", APIMode: MonitorAPIModeResponses, TimeoutSeconds: 600}}
	svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
	svc.externalClient = &http.Client{Transport: upstreamModelsTransport(func(*http.Request) (*http.Response, error) { t.Fatal("enqueue cannot generate"); return nil, nil })}
	_, err := svc.EnqueueFingerprint(context.Background(), 3)
	require.ErrorIs(t, err, ErrIntelligenceInvalid)
	require.Nil(t, repo.queued)
	repo.plan.FingerprintEnabled = true
	run, err := svc.EnqueueFingerprint(context.Background(), 3)
	require.NoError(t, err)
	require.Equal(t, IntelligenceMonitorTestFingerprint, run.TestKind)
	require.Equal(t, IntelligenceMonitorFingerprintPrompt, run.Prompt)
	require.Equal(t, "pending", run.Status)
	require.Nil(t, run.Fingerprint)
	require.Equal(t, "encrypted:secret", repo.queued.RequestKeyEncrypted)
	encoded, err := json.Marshal(run)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "encrypted:secret")
	_, err = svc.Enqueue(context.Background(), 3)
	require.NoError(t, err)
	require.Equal(t, IntelligenceMonitorTestPelican, repo.queued.TestKind)
	require.Equal(t, IntelligenceMonitorPrompt, repo.queued.Prompt)
}

func TestIntelligenceFingerprintSaveDefaultsAndPausePreserveOptIn(t *testing.T) {
	repo := &intelligenceTestRepository{}
	svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
	name, endpoint, key := "Fingerprint", "https://8.8.8.8", "sample-key"
	input := IntelligenceMonitorInput{Name: &name, Endpoint: &endpoint, APIKey: &key}
	created, err := svc.SavePlan(context.Background(), 0, 1, input)
	require.NoError(t, err)
	require.False(t, created.FingerprintEnabled)
	on, off := true, false
	input.FingerprintEnabled = &on
	created, err = svc.SavePlan(context.Background(), 0, 1, input)
	require.NoError(t, err)
	require.True(t, created.FingerprintEnabled)
	repo.plan = created
	repo.plan.ID = 3
	paused, err := svc.SavePlan(context.Background(), 3, 1, IntelligenceMonitorInput{Enabled: &off})
	require.NoError(t, err)
	require.True(t, paused.FingerprintEnabled)
	require.False(t, paused.Enabled)
	require.True(t, paused.AllowWhileBusy)
	require.False(t, intelligenceEnabledOnly(IntelligenceMonitorInput{Enabled: &off, FingerprintEnabled: &off}))
	disabled, err := svc.SavePlan(context.Background(), 3, 1, IntelligenceMonitorInput{FingerprintEnabled: &off})
	require.NoError(t, err)
	require.False(t, disabled.FingerprintEnabled)
}

type fingerprintBatchedRepository struct {
	intelligenceTestRepository
	data    *IntelligenceMonitorPlanListData
	queries []IntelligenceMonitorRunQuery
}

func (r *fingerprintBatchedRepository) LoadPlanListData(context.Context, []int64) (*IntelligenceMonitorPlanListData, error) {
	return r.data, nil
}
func (r *fingerprintBatchedRepository) ListPlans(context.Context) ([]*IntelligenceMonitorPlan, error) {
	return []*IntelligenceMonitorPlan{r.plan}, nil
}
func (r *fingerprintBatchedRepository) ListRuns(_ context.Context, q IntelligenceMonitorRunQuery) (*IntelligenceMonitorRunPage, error) {
	r.queries = append(r.queries, q)
	return &IntelligenceMonitorRunPage{Items: []*IntelligenceMonitorRun{}}, nil
}
func TestIntelligenceFingerprintGalleryRemainsSeparateAndBounded(t *testing.T) {
	repo := &fingerprintBatchedRepository{intelligenceTestRepository: intelligenceTestRepository{plan: &IntelligenceMonitorPlan{PelicanEnabled: true, ID: 3, Name: "Test", SourceType: "external", FingerprintEnabled: true}}, data: &IntelligenceMonitorPlanListData{Runs: map[int64][]*IntelligenceMonitorRun{3: {{ID: 8, Status: "succeeded", TestKind: IntelligenceMonitorTestPelican}}}, FingerprintRuns: map[int64][]*IntelligenceMonitorRun{3: {{ID: 70, Status: "running", TestKind: IntelligenceMonitorTestFingerprint}}}}}
	for id := int64(69); id > 0; id-- {
		repo.data.FingerprintRuns[3] = append(repo.data.FingerprintRuns[3], &IntelligenceMonitorRun{ID: id, Status: "succeeded", TestKind: IntelligenceMonitorTestFingerprint, Fingerprint: &IntelligenceFingerprint{Verdict: "match"}})
	}
	svc := NewIntelligenceMonitorService(repo, upstreamTestEncryptor{}, nil, nil, nil, nil, nil)
	plans, err := svc.ListPlans(context.Background())
	require.NoError(t, err)
	require.Equal(t, int64(8), plans[0].LatestRun.ID)
	require.Len(t, plans[0].RecentRuns, 1)
	require.Equal(t, int64(70), plans[0].FingerprintLatestRun.ID)
	require.Len(t, plans[0].FingerprintRecentRuns, 60)
	repo.plan.FingerprintEnabled = false
	plans, err = svc.ListPlans(context.Background())
	require.NoError(t, err)
	require.Nil(t, plans[0].FingerprintLatestRun)
	require.Empty(t, plans[0].FingerprintRecentRuns)
	require.Len(t, plans[0].RecentRuns, 1)
	_, err = svc.ListRuns(context.Background(), IntelligenceMonitorRunQuery{})
	require.NoError(t, err)
	require.Equal(t, IntelligenceMonitorTestPelican, repo.queries[0].TestKind)
	_, err = svc.ListRuns(context.Background(), IntelligenceMonitorRunQuery{TestKind: IntelligenceMonitorTestFingerprint})
	require.NoError(t, err)
	require.Equal(t, IntelligenceMonitorTestFingerprint, repo.queries[1].TestKind)
	_, err = svc.ListRuns(context.Background(), IntelligenceMonitorRunQuery{TestKind: "all"})
	require.ErrorIs(t, err, ErrIntelligenceInvalid)
	require.Len(t, repo.queries, 2)
}

func TestIntelligenceFingerprintPlanSummaryUsesNewerRunWithoutChangingArtwork(t *testing.T) {
	earlier := time.Date(2026, 9, 27, 8, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Minute)
	pelicanRate := &UpstreamRemoteBillingSnapshot{EffectiveRateMultiplier: listPtrFloat64(1)}
	fingerprintRate := &UpstreamRemoteBillingSnapshot{EffectiveRateMultiplier: listPtrFloat64(2)}
	for _, tc := range []struct {
		name                         string
		pelicanID, fingerprintID     int64
		pelicanTime, fingerprintTime time.Time
		fingerprintSource            string
		fingerprintRate              *UpstreamRemoteBillingSnapshot
		wantFingerprint              bool
	}{
		{"newer fingerprint refreshes multiplier", 10, 20, earlier, later, "New group", fingerprintRate, true},
		{"same timestamp newer fingerprint ID wins", 10, 20, earlier, earlier, "New group", fingerprintRate, true},
		{"older fingerprint with larger ID stays historical", 10, 20, later, earlier, "Old fingerprint group", fingerprintRate, false},
		{"same timestamp newer artwork ID wins", 20, 10, earlier, earlier, "Old fingerprint group", fingerprintRate, false},
		{"newer fingerprint without rate keeps unknown", 10, 20, earlier, later, "Changed source", nil, true},
		{"newer fingerprint missing source uses current name", 10, 20, earlier, later, "", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			artwork := &IntelligenceMonitorRun{ID: tc.pelicanID, PlanID: 3, TestKind: IntelligenceMonitorTestPelican, Status: "succeeded", CreatedAt: tc.pelicanTime, SourceName: "Artwork group", RateSnapshot: pelicanRate}
			fingerprint := &IntelligenceMonitorRun{ID: tc.fingerprintID, PlanID: 3, TestKind: IntelligenceMonitorTestFingerprint, Status: "succeeded", CreatedAt: tc.fingerprintTime, SourceName: tc.fingerprintSource, RateSnapshot: tc.fingerprintRate}
			repo := &fingerprintBatchedRepository{
				intelligenceTestRepository: intelligenceTestRepository{plan: &IntelligenceMonitorPlan{PelicanEnabled: true, ID: 3, Name: "Comparison", SourceType: "local_group", FingerprintEnabled: true}},
				data: &IntelligenceMonitorPlanListData{
					Runs:            map[int64][]*IntelligenceMonitorRun{3: {artwork}},
					FingerprintRuns: map[int64][]*IntelligenceMonitorRun{3: {fingerprint}},
					SourceNames:     map[int64]string{3: "Current group"},
				},
			}
			svc := NewIntelligenceMonitorService(repo, nil, nil, nil, nil, nil, nil)
			plans, err := svc.ListPlans(context.Background())
			require.NoError(t, err)
			require.Len(t, plans, 1)
			plan := plans[0]
			require.Same(t, artwork, plan.LatestRun, "summary selection must not replace the artwork's latest run")
			require.Same(t, fingerprint, plan.FingerprintLatestRun)
			require.Equal(t, []*IntelligenceMonitorRun{artwork}, plan.RecentRuns)
			require.Equal(t, []*IntelligenceMonitorRun{fingerprint}, plan.FingerprintRecentRuns)
			want := artwork
			if tc.wantFingerprint {
				want = fingerprint
			}
			require.Equal(t, want.RateSnapshot, plan.RateSnapshot)
			wantSource := want.SourceName
			if wantSource == "" {
				wantSource = "Current group"
			}
			require.Equal(t, wantSource, plan.SourceName)
		})
	}
}
