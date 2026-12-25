package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceFingerprintOnlyPostgresScheduling(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := &service.IntelligenceMonitorPlan{
		Name: "Fingerprint only", SourceType: "external", Endpoint: "https://example.test",
		APIKeyEncrypted: "cipher:test-only", APIMode: "responses", Model: "gpt-6.3-astra",
		Enabled: true, FingerprintEnabled: true, PelicanEnabled: false,
		IntervalSeconds: 1200, FingerprintIntervalSeconds: 300, TimeoutSeconds: 600, CreatedBy: 1,
	}
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Nil(t, plan.NextRunAt)
	require.NotNil(t, plan.FingerprintNextRunAt)

	// Reapplying the additive migration must leave the selected tests unchanged.
	migration, err := migrations.FS.ReadFile("295_intelligence_monitor_pelican_enabled.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(migration))
	require.NoError(t, err)
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.False(t, plan.PelicanEnabled)
	require.True(t, plan.FingerprintEnabled)
	require.Equal(t, "gpt-6.3-astra", plan.Model)

	// Even a stale due timestamp cannot authorize artwork via either path.
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET next_run_at=NOW() WHERE id=$1`, plan.ID)
	require.NoError(t, err)
	artDue, err := repo.DuePlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, artDue)
	fpDue, err := repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, []int64{plan.ID}, fpDue)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, ""), false), service.ErrIntelligenceInvalid)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "pelican"), true), service.ErrIntelligenceNotFound)

	_, err = repo.SetPlansEnabled(ctx, false)
	require.NoError(t, err)
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, plan.NextRunAt)
	require.Nil(t, plan.FingerprintNextRunAt)
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), false))
	manual, err := repo.ClaimNextForKind(ctx, "solo-manual", "fingerprint", 1)
	require.NoError(t, err)
	require.NotNil(t, manual)
	// The pause/resume exception must not be used to change the test kinds
	// while another worker owns the job.
	changed := *plan
	changed.PelicanEnabled, changed.AllowWhileBusy = true, true
	require.ErrorIs(t, repo.SavePlan(ctx, &changed), service.ErrIntelligenceBusy)
	manual.Status = "failed"
	require.NoError(t, repo.CompleteRun(ctx, manual))
	_, err = repo.SetPlansEnabled(ctx, true)
	require.NoError(t, err)
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, plan.NextRunAt)
	require.NotNil(t, plan.FingerprintNextRunAt)
	fp := fingerprintRepositoryRun(plan, "fingerprint")
	fp.Trigger, fp.Model = "scheduled", plan.Model
	require.NoError(t, repo.Enqueue(ctx, fp, true))
	claimed, err := repo.ClaimNextForKind(ctx, "solo-fp", "fingerprint", 1)
	require.NoError(t, err)
	require.NotNil(t, claimed)
	require.Equal(t, plan.Model, claimed.Model)
	claimed.Status = "succeeded"
	require.NoError(t, repo.CompleteRun(ctx, claimed))
	plan, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, plan.LastRunAt)
	require.Nil(t, plan.NextRunAt)
	require.WithinDuration(t, plan.FingerprintLastRunAt.Add(5*time.Minute), *plan.FingerprintNextRunAt, time.Second)

	// Switching artwork on and off again must not alter fingerprint timing.
	due := *plan.FingerprintNextRunAt
	plan.PelicanEnabled = true
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.NotNil(t, plan.NextRunAt)
	require.Equal(t, due, *plan.FingerprintNextRunAt)
	stale := fingerprintRepositoryRun(plan, "pelican")
	plan.PelicanEnabled = false
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.Nil(t, plan.NextRunAt)
	require.Equal(t, due, *plan.FingerprintNextRunAt)
	require.ErrorIs(t, repo.Enqueue(ctx, stale, false), service.ErrIntelligenceNotFound)
	plan.FingerprintEnabled = false
	require.ErrorIs(t, repo.SavePlan(ctx, plan), service.ErrIntelligenceInvalid)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET fingerprint_enabled=FALSE WHERE id=$1`, plan.ID)
	require.Error(t, err, "at least one kind must remain selected")
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM intelligence_monitor_runs WHERE test_kind='pelican'`).Scan(&count))
	require.Zero(t, count)
}

func TestIntelligenceFingerprintOnlyPostgresHidesArtworkWithoutDeletingIt(t *testing.T) {
	db, ctx, repo := publicPelicanTestDB(t)
	cfg := service.DefaultIntelligencePublicDisplay()
	cfg.Enabled, cfg.PlanIDs = true, []int64{101}
	require.NoError(t, repo.SavePublicDisplay(ctx, cfg))
	runID := publicPelicanInsertRun(t, ctx, db, 101, "pelican", "local_group", 1, "succeeded")
	plan, err := repo.GetPlan(ctx, 101)
	require.NoError(t, err)
	plan.PelicanEnabled, plan.FingerprintEnabled = false, true
	require.NoError(t, repo.SavePlan(ctx, plan))
	require.ErrorIs(t, repo.SavePublicDisplay(ctx, cfg), service.ErrIntelligenceInvalid)
	public, err := repo.ListPublicPelican(ctx, []int64{1})
	require.NoError(t, err)
	require.Empty(t, public.Items)
	_, err = repo.GetPublicPelicanRun(ctx, runID, []int64{1})
	require.ErrorIs(t, err, service.ErrIntelligenceNotFound)
	art, err := repo.GetRun(ctx, runID)
	require.NoError(t, err)
	require.Contains(t, art.HTML, "<svg>")
	plan.PelicanEnabled = true
	require.NoError(t, repo.SavePlan(ctx, plan))
	_, err = repo.GetPublicPelicanRun(ctx, runID, []int64{1})
	require.NoError(t, err)
}

func TestIntelligenceFingerprintOnlyPostgresOAuthCooldown(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	_, err := db.ExecContext(ctx, `INSERT INTO accounts(id) VALUES (91);
INSERT INTO intelligence_monitor_plans(id,name,source_type,account_id,created_by,enabled,pelican_enabled,fingerprint_enabled,fingerprint_next_run_at)
 VALUES(85,'Fingerprint only','openai_oauth',91,1,TRUE,FALSE,TRUE,NOW())`)
	require.NoError(t, err)
	until := time.Now().UTC().Add(30 * time.Second).Truncate(time.Microsecond)
	require.NoError(t, repo.DeferOAuthMonitor(ctx, 85, 91, until))
	plan, err := repo.GetPlan(ctx, 85)
	require.NoError(t, err)
	require.Nil(t, plan.NextRunAt)
	require.Equal(t, until, plan.FingerprintNextRunAt.UTC())
}
