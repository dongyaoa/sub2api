package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceFingerprintSchedulePostgresEditsPreserveOtherCountdown(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Independent edits", true, true)
	_, err := db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET next_run_at=NOW()+INTERVAL '2 hours',fingerprint_next_run_at=NOW()+INTERVAL '3 hours' WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	originalPelican, originalFingerprint := *plan.NextRunAt, *plan.FingerprintNextRunAt
	plan.Name = "Renamed"
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Equal(t, originalPelican, *plan.NextRunAt)
	require.Equal(t, originalFingerprint, *plan.FingerprintNextRunAt, "metadata edits preserve both timers")
	plan.FingerprintIntervalSeconds = 600
	beforeEdit := time.Now()
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Equal(t, originalPelican, *plan.NextRunAt)
	require.WithinDuration(t, beforeEdit.Add(600*time.Second), *plan.FingerprintNextRunAt, 3*time.Second)
	fingerprintNext := *plan.FingerprintNextRunAt
	plan.IntervalSeconds = 123
	beforeEdit = time.Now()
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.WithinDuration(t, beforeEdit.Add(123*time.Second), *plan.NextRunAt, 3*time.Second)
	require.Equal(t, fingerprintNext, *plan.FingerprintNextRunAt)
	pelicanNext := *plan.NextRunAt
	plan.FingerprintEnabled = false
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Nil(t, plan.FingerprintNextRunAt)
	require.Equal(t, pelicanNext, *plan.NextRunAt, "disabling fingerprint does not move the artwork schedule")
	plan.FingerprintEnabled = true
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.NotNil(t, plan.FingerprintNextRunAt)
	require.Equal(t, pelicanNext, *plan.NextRunAt)
	plan.Enabled = false
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Nil(t, plan.NextRunAt)
	require.Nil(t, plan.FingerprintNextRunAt)
	plan.Enabled = true
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.NotNil(t, plan.NextRunAt)
	require.NotNil(t, plan.FingerprintNextRunAt)
}

func TestIntelligenceFingerprintSchedulePostgresSerialDueWorkNeverAccumulates(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Serial independent schedules", true, true)
	due, err := repo.DuePlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, []int64{plan.ID}, due)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET fingerprint_next_run_at=NOW()+INTERVAL '1 hour' WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	fingerprintDue, err := repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, fingerprintDue)
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "pelican"), true))
	artwork, err := repo.ClaimNext(ctx, "artwork-worker")
	require.NoError(t, err)
	require.NotNil(t, artwork)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET fingerprint_next_run_at=NOW() WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	fingerprintDue, err = repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, []int64{plan.ID}, fingerprintDue, "a running artwork does not block scheduling fingerprint")
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true))
	for range 3 {
		fingerprintDue, err = repo.DueFingerprintPlanIDs(ctx, 10)
		require.NoError(t, err)
		require.Empty(t, fingerprintDue)
		require.Error(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true))
	}
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_runs WHERE plan_id=$1 AND test_kind='fingerprint'`, plan.ID).Scan(&count))
	require.Equal(t, 1, count)
	next, err := repo.ClaimNext(ctx, "blocked-fingerprint-worker")
	require.NoError(t, err)
	require.Nil(t, next)
	// The global switch pauses future schedules but preserves queued work.
	plan.Enabled, plan.AllowWhileBusy = false, true
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Nil(t, plan.NextRunAt)
	require.Nil(t, plan.FingerprintNextRunAt)
	artwork.Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, artwork))
	next, err = repo.ClaimNext(ctx, "paused-fingerprint-worker")
	require.NoError(t, err)
	require.NotNil(t, next)
	require.Equal(t, "fingerprint", next.TestKind)
	next.Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, next))
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, plan.NextRunAt)
	require.Nil(t, plan.FingerprintNextRunAt, "completion cannot resume a paused plan")
	require.NotNil(t, plan.LastRunAt)
	require.NotNil(t, plan.FingerprintLastRunAt)
	plan.Enabled, plan.AllowWhileBusy = true, false
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.NotNil(t, plan.NextRunAt)
	require.NotNil(t, plan.FingerprintNextRunAt)
	require.NoError(t, repo.ArchivePlan(ctx, plan.ID))
	var active bool
	var artworkNext, fingerprintNext *time.Time
	require.NoError(t, db.QueryRowContext(ctx, `SELECT enabled,next_run_at,fingerprint_next_run_at FROM intelligence_monitor_plans WHERE id=$1`, plan.ID).Scan(&active, &artworkNext, &fingerprintNext))
	require.False(t, active)
	require.Nil(t, artworkNext)
	require.Nil(t, fingerprintNext)
}

func TestIntelligenceBorrowedKeyPostgresSurvivesRebindArchiveAndPurge(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	_, err := db.ExecContext(ctx, `ALTER TABLE api_keys ADD COLUMN user_id BIGINT NOT NULL DEFAULT 7,ADD COLUMN key TEXT NOT NULL DEFAULT 'fixture-key';
INSERT INTO api_keys(id,status) VALUES(11,'active'),(12,'active'),(13,'active'),(14,'active')`)
	require.NoError(t, err)
	newPlan := func(name string, keyID int64, borrowed bool) *service.IntelligenceMonitorPlan {
		owner, group := int64(7), int64(9)
		p := &service.IntelligenceMonitorPlan{PelicanEnabled: true, Name: name, SourceType: "local_group", APIMode: "responses", IntervalSeconds: 300, TimeoutSeconds: 600, CreatedBy: owner, GroupID: &group, LocalAPIKeyID: &keyID, LocalKeyOwnerID: &owner, LocalAPIKeyBorrowed: borrowed}
		require.NoError(t, repo.SavePlan(ctx, p))
		return p
	}
	assertStatus := func(id int64, expected string) {
		var status string
		require.NoError(t, db.QueryRowContext(ctx, `SELECT status FROM api_keys WHERE id=$1`, id).Scan(&status))
		require.Equal(t, expected, status)
	}
	borrowed := newPlan("Borrowed", 11, true)
	stored, err := repo.GetPlan(ctx, borrowed.ID)
	require.NoError(t, err)
	require.True(t, stored.LocalAPIKeyBorrowed)
	otherKey := int64(12)
	stored.LocalAPIKeyID = &otherKey
	require.NoError(t, repo.SavePlan(ctx, stored))
	assertStatus(11, "active")
	require.NoError(t, repo.ArchivePlan(ctx, stored.ID))
	assertStatus(12, "active")
	keys, err := (&upstreamCenterRepository{db: db}).PurgeStorage(ctx, service.UpstreamStoragePurgeInput{Kind: "intelligence", ID: stored.ID, ConfirmName: stored.Name})
	require.NoError(t, err)
	require.Empty(t, keys)
	assertStatus(12, "active")
	directPurge := newPlan("Borrowed direct purge", 11, true)
	keys, err = (&upstreamCenterRepository{db: db}).PurgeStorage(ctx, service.UpstreamStoragePurgeInput{Kind: "intelligence", ID: directPurge.ID, ConfirmName: directPurge.Name})
	require.NoError(t, err)
	require.Empty(t, keys)
	assertStatus(11, "active")
	managed := newPlan("Managed legacy", 13, false)
	otherKey = 14
	managed.LocalAPIKeyID = &otherKey
	require.NoError(t, repo.SavePlan(ctx, managed))
	assertStatus(13, "disabled")
	keys, err = (&upstreamCenterRepository{db: db}).PurgeStorage(ctx, service.UpstreamStoragePurgeInput{Kind: "intelligence", ID: managed.ID, ConfirmName: managed.Name})
	require.NoError(t, err)
	require.Equal(t, []string{"fixture-key"}, keys)
	assertStatus(14, "disabled")
}
