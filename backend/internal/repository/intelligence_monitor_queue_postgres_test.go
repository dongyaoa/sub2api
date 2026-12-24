package repository

import (
	"fmt"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceQueuePostgresIndependentPoolsAndFIFO(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	var artwork []*service.IntelligenceMonitorRun
	var firstPlan *service.IntelligenceMonitorPlan
	for i := range 10 {
		plan := fingerprintRepositoryPlan(t, ctx, repo, fmt.Sprintf("Artwork %d", i), false, true)
		if i == 0 {
			firstPlan = plan
		}
		run := fingerprintRepositoryRun(plan, "pelican")
		run.TimeoutSeconds = 900
		require.NoError(t, repo.Enqueue(ctx, run, false))
		artwork = append(artwork, run)
	}
	// The oldest fingerprint is for a plan whose artwork will still be running.
	companion := fingerprintRepositoryRun(firstPlan, "fingerprint")
	require.NoError(t, repo.Enqueue(ctx, companion, false))
	fingerprint := []*service.IntelligenceMonitorRun{companion}
	for i := range 5 {
		plan := fingerprintRepositoryPlan(t, ctx, repo, fmt.Sprintf("Fingerprint %d", i), false, true)
		run := fingerprintRepositoryRun(plan, "fingerprint")
		require.NoError(t, repo.Enqueue(ctx, run, false))
		fingerprint = append(fingerprint, run)
	}
	// Equal timestamps exercise the id tie-breaker as well as insertion order.
	_, err := db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET created_at='2026-09-01T00:00:00Z'`)
	require.NoError(t, err)
	var runningArtwork, runningFingerprint []*service.IntelligenceMonitorRun
	for i := range 8 {
		run, err := repo.ClaimNextForKind(ctx, fmt.Sprintf("art-%d", i), "pelican", 8)
		require.NoError(t, err)
		require.NotNil(t, run)
		require.Equal(t, artwork[i].ID, run.ID)
		runningArtwork = append(runningArtwork, run)
	}
	run, err := repo.ClaimNextForKind(ctx, "art-full", "pelican", 8)
	require.NoError(t, err)
	require.Nil(t, run)
	for i := range 4 {
		run, err := repo.ClaimNextForKind(ctx, fmt.Sprintf("fingerprint-%d", i), "fingerprint", 4)
		require.NoError(t, err)
		require.NotNil(t, run, "eight long drawings must leave the independent fingerprint pool available")
		require.Equal(t, fingerprint[i].ID, run.ID, "the same plan's drawing must not block its fingerprint request")
		runningFingerprint = append(runningFingerprint, run)
	}
	run, err = repo.ClaimNextForKind(ctx, "fingerprint-full", "fingerprint", 4)
	require.NoError(t, err)
	require.Nil(t, run)
	var active, duplicates int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_runs WHERE status='running'`).Scan(&active))
	require.Equal(t, 12, active)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT plan_id,test_kind FROM intelligence_monitor_runs WHERE status='running' GROUP BY plan_id,test_kind HAVING COUNT(*)>1) duplicate_plans`).Scan(&duplicates))
	require.Zero(t, duplicates)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(firstPlan, "fingerprint"), false), service.ErrIntelligenceBusy)
	var leaseSeconds float64
	require.NoError(t, db.QueryRowContext(ctx, `SELECT EXTRACT(EPOCH FROM lease_until-started_at) FROM intelligence_monitor_runs WHERE id=$1`, runningArtwork[0].ID).Scan(&leaseSeconds))
	require.Equal(t, float64(900+service.IntelligenceMonitorLeaseGraceSeconds), leaseSeconds)
	// Completion releases capacity immediately; the next eligible oldest run wins.
	runningArtwork[0].Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, runningArtwork[0]))
	run, err = repo.ClaimNextForKind(ctx, "art-released", "pelican", 8)
	require.NoError(t, err)
	require.NotNil(t, run)
	require.Equal(t, artwork[8].ID, run.ID)
	runningFingerprint[0].Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, runningFingerprint[0]))
	run, err = repo.ClaimNextForKind(ctx, "fingerprint-released", "fingerprint", 4)
	require.NoError(t, err)
	require.NotNil(t, run)
	require.Equal(t, fingerprint[4].ID, run.ID, "completion releases capacity for the oldest waiting fingerprint")
}

func TestIntelligenceQueuePostgresConcurrentInstancesRespectPoolLimit(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	var queued []*service.IntelligenceMonitorRun
	var contenders []*intelligenceMonitorRepository
	for i := range 12 {
		plan := fingerprintRepositoryPlan(t, ctx, repo, fmt.Sprintf("Concurrent %d", i), false, false)
		run := fingerprintRepositoryRun(plan, "pelican")
		require.NoError(t, repo.Enqueue(ctx, run, false))
		queued = append(queued, run)
		contenders = append(contenders, &intelligenceMonitorRepository{db: fingerprintRepositoryConnection(t, ctx, db)})
	}
	lock, err := db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.ExecContext(ctx, `SELECT pg_advisory_xact_lock(245,1)`)
	require.NoError(t, err)
	type result struct {
		run *service.IntelligenceMonitorRun
		err error
	}
	results := make(chan result, len(contenders))
	started := make(chan struct{}, len(contenders))
	for i, contender := range contenders {
		go func() {
			started <- struct{}{}
			run, err := contender.ClaimNextForKind(ctx, fmt.Sprintf("instance-%d", i), "pelican", 8)
			results <- result{run, err}
		}()
	}
	for range contenders {
		<-started
	}
	select {
	case result := <-results:
		t.Fatalf("claim bypassed the global lock: run=%v error=%v", result.run, result.err)
	case <-time.After(50 * time.Millisecond):
	}
	require.NoError(t, lock.Commit())
	seen := make(map[int64]bool)
	for range contenders {
		select {
		case result := <-results:
			require.NoError(t, result.err)
			if result.run != nil {
				require.False(t, seen[result.run.ID], "the same run must not be claimed by two instances")
				seen[result.run.ID] = true
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.Len(t, seen, 8, "the pool limit applies across independent database connections")
	for i, run := range queued {
		require.Equal(t, i < 8, seen[run.ID], "claims preserve FIFO despite racing instances")
	}
}

func TestIntelligenceQueuePostgresConcurrentKindsRunTogetherForSamePlan(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Shared credential", true, true)
	for _, kind := range []string{"pelican", "fingerprint"} {
		require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, kind), false))
	}
	type result struct {
		run *service.IntelligenceMonitorRun
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, kind := range []string{"pelican", "fingerprint"} {
		other := &intelligenceMonitorRepository{db: fingerprintRepositoryConnection(t, ctx, db)}
		go func() {
			<-start
			run, err := other.ClaimNextForKind(ctx, "same-plan-"+kind, kind, 4)
			results <- result{run, err}
		}()
	}
	close(start)
	claimed := make(map[string]*service.IntelligenceMonitorRun)
	for range 2 {
		select {
		case result := <-results:
			require.NoError(t, result.err)
			require.NotNil(t, result.run, "a different kind running for this plan cannot consume this pool's capacity")
			require.Equal(t, plan.ID, result.run.PlanID)
			claimed[result.run.TestKind] = result.run
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.Len(t, claimed, 2)
	for _, kind := range []string{"pelican", "fingerprint"} {
		require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, kind), false), service.ErrIntelligenceBusy)
		next, err := repo.ClaimNextForKind(ctx, "no-duplicate-"+kind, kind, 4)
		require.NoError(t, err)
		require.Nil(t, next, "a claimed request cannot execute twice even with spare pool capacity")
	}
	claimed["fingerprint"].Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, claimed["fingerprint"]))
	stored, err := repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.FingerprintNextRunAt, "fingerprint gets its own next interval while the drawing remains active")
	require.Nil(t, stored.NextRunAt)
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(stored, "fingerprint"), false))
	next, err := repo.ClaimNextForKind(ctx, "second-fingerprint-during-drawing", "fingerprint", 4)
	require.NoError(t, err)
	require.NotNil(t, next)
	require.NotEqual(t, claimed["fingerprint"].ID, next.ID)
	claimed["pelican"].Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, claimed["pelican"]))
	stored, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.NextRunAt)
	require.Nil(t, stored.FingerprintNextRunAt, "completing the drawing cannot alter an active fingerprint's schedule")
}

func TestIntelligenceQueuePostgresSixtyFourPerPoolAcrossInstances(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	require.NoError(t, repo.SaveConcurrency(ctx, service.IntelligenceMonitorConcurrency{MaxConcurrency: 64, FingerprintMaxConcurrency: 64}))
	for i := range 65 {
		plan := fingerprintRepositoryPlan(t, ctx, repo, fmt.Sprintf("Sixty-four paired plans %d", i), false, true)
		for _, kind := range []string{"pelican", "fingerprint"} {
			require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, kind), false))
		}
	}
	type result struct {
		runs []*service.IntelligenceMonitorRun
		err  error
	}
	results := make(chan result, 8)
	start := make(chan struct{})
	for i := range 8 {
		other := &intelligenceMonitorRepository{db: fingerprintRepositoryConnection(t, ctx, db)}
		kind := []string{"pelican", "fingerprint"}[i%2]
		go func() {
			<-start
			var runs []*service.IntelligenceMonitorRun
			for {
				run, err := other.ClaimNextForKind(ctx, fmt.Sprintf("paired-instance-%d", i), kind, 4)
				if err != nil || run == nil {
					results <- result{runs: runs, err: err}
					return
				}
				runs = append(runs, run)
			}
		}()
	}
	close(start)
	seen := make(map[int64]bool)
	for range 8 {
		select {
		case result := <-results:
			require.NoError(t, result.err)
			for _, run := range result.runs {
				require.False(t, seen[run.ID], "two instances cannot start the same request")
				seen[run.ID] = true
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	require.Len(t, seen, 128, "both pools must use all configured slots even for the same 64 plans")
	state, err := repo.GetConcurrency(ctx)
	require.NoError(t, err)
	require.Equal(t, 64, state.PelicanRunning)
	require.Equal(t, 64, state.FingerprintRunning)
	require.Equal(t, 1, state.PelicanPending)
	require.Equal(t, 1, state.FingerprintPending)
	var paired int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM (SELECT plan_id FROM intelligence_monitor_runs WHERE status='running' GROUP BY plan_id HAVING COUNT(*)=2) paired_plans`).Scan(&paired))
	require.Equal(t, 64, paired)
}
