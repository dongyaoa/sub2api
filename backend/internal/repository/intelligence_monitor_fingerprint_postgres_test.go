package repository

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func fingerprintRepositoryPlan(t *testing.T, ctx context.Context, repo *intelligenceMonitorRepository, name string, enabled, fingerprint bool) *service.IntelligenceMonitorPlan {
	t.Helper()
	plan := &service.IntelligenceMonitorPlan{PelicanEnabled: true, Name: name, SourceType: "external", Endpoint: "https://example.test", APIKeyEncrypted: "cipher:test-only", APIMode: "responses", Enabled: enabled, FingerprintEnabled: fingerprint, IntervalSeconds: 97, TimeoutSeconds: 600, CreatedBy: 1}
	require.NoError(t, repo.SavePlan(ctx, plan))
	return plan
}

func fingerprintRepositoryRun(plan *service.IntelligenceMonitorPlan, kind string) *service.IntelligenceMonitorRun {
	rate := 1.25
	run := &service.IntelligenceMonitorRun{PlanID: plan.ID, PlanUpdatedAt: plan.UpdatedAt, PlanName: plan.Name, TestKind: kind, Trigger: "manual", Model: service.IntelligenceMonitorModel, ReasoningEffort: service.IntelligenceMonitorReasoning, Prompt: service.IntelligenceMonitorPrompt, SourceType: plan.SourceType, SourceName: plan.Name, SourceEndpoint: plan.Endpoint, SourceSnapshot: map[string]any{"source": "private-schema-fixture"}, RateSnapshot: &service.UpstreamRemoteBillingSnapshot{GroupRateMultiplier: &rate, Source: "fixture", Status: "ok"}, NotesSnapshot: map[string]string{"group": "private group"}, APIMode: plan.APIMode, TimeoutSeconds: plan.TimeoutSeconds, RequestKeyEncrypted: plan.APIKeyEncrypted}
	if kind == service.IntelligenceMonitorTestFingerprint {
		run.Prompt = service.IntelligenceMonitorFingerprintPrompt
	}
	return run
}

func fingerprintRepositoryConnection(t *testing.T, ctx context.Context, db *sql.DB) *sql.DB {
	t.Helper()
	var schema string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schema))
	other, err := sql.Open("postgres", os.Getenv("UPSTREAM_TEST_DATABASE_URL"))
	require.NoError(t, err)
	other.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = other.Close() })
	_, err = other.ExecContext(ctx, `SET search_path TO `+pqQuoteIdentifier(schema))
	require.NoError(t, err)
	return other
}

func TestIntelligenceFingerprintPostgresEnqueueKindChecksAndSnapshots(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Scheduled pair", true, false)
	fingerprint := fingerprintRepositoryRun(plan, service.IntelligenceMonitorTestFingerprint)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprint, false), service.ErrIntelligenceInvalid)
	invalid := fingerprintRepositoryRun(plan, "unknown")
	require.ErrorIs(t, repo.Enqueue(ctx, invalid, false), service.ErrIntelligenceInvalid)
	plan.FingerprintEnabled = true
	require.NoError(t, repo.SavePlan(ctx, plan))
	stored, err := repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.True(t, stored.FingerprintEnabled)
	// Capturing a plan before its configuration changed cannot queue a stale job.
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprint, false), service.ErrIntelligenceNotFound)
	fingerprint = fingerprintRepositoryRun(plan, service.IntelligenceMonitorTestFingerprint)
	pelican := fingerprintRepositoryRun(plan, "")
	pelican.Trigger = "scheduled"
	require.NoError(t, repo.Enqueue(ctx, pelican, true))
	require.Equal(t, service.IntelligenceMonitorTestPelican, pelican.TestKind)
	page, err := repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, TestKind: "fingerprint", Page: 1, PageSize: 60})
	require.NoError(t, err)
	require.Zero(t, page.Total, "a pelican schedule never creates a companion")
	stored, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.FingerprintNextRunAt, "queuing artwork does not consume the fingerprint countdown")
	fingerprint.Trigger = "scheduled"
	require.NoError(t, repo.Enqueue(ctx, fingerprint, true))
	page, err = repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, TestKind: "fingerprint", Page: 1, PageSize: 60})
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total)
	companion, err := repo.GetRun(ctx, page.Items[0].ID)
	require.NoError(t, err)
	require.Equal(t, service.IntelligenceMonitorFingerprintPrompt, companion.Prompt)
	require.NotEqual(t, pelican.Prompt, companion.Prompt)
	require.Equal(t, pelican.Trigger, companion.Trigger)
	require.Equal(t, pelican.Model, companion.Model)
	require.Equal(t, pelican.ReasoningEffort, companion.ReasoningEffort)
	require.Equal(t, pelican.SourceType, companion.SourceType)
	require.Equal(t, pelican.SourceName, companion.SourceName)
	require.Equal(t, pelican.SourceEndpoint, companion.SourceEndpoint)
	require.Equal(t, pelican.SourceSnapshot, companion.SourceSnapshot)
	require.Equal(t, pelican.RateSnapshot, companion.RateSnapshot)
	require.Equal(t, pelican.NotesSnapshot, companion.NotesSnapshot)
	require.Equal(t, pelican.APIMode, companion.APIMode)
	require.Equal(t, pelican.TimeoutSeconds, companion.TimeoutSeconds)
	require.Equal(t, pelican.RequestKeyEncrypted, companion.RequestKeyEncrypted)
	require.Empty(t, page.Items[0].RequestKeyEncrypted)
	stored, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.Nil(t, stored.NextRunAt)
	require.Nil(t, stored.FingerprintNextRunAt, "each active kind consumes only its own countdown")
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprint, false), service.ErrIntelligenceBusy)
	require.ErrorIs(t, repo.ArchivePlan(ctx, plan.ID), service.ErrIntelligenceBusy)
	page, err = repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, Page: 1, PageSize: 20})
	require.NoError(t, err)
	require.Equal(t, int64(1), page.Total, "default gallery excludes fingerprint")
	require.Equal(t, pelican.ID, page.Items[0].ID)
	_, err = repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{TestKind: "unknown", Page: 1, PageSize: 20})
	require.ErrorIs(t, err, service.ErrIntelligenceInvalid)
}

func TestIntelligenceFingerprintPostgresIndependentEnqueueIsAtomicAndConcurrentSafe(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Atomic round", true, true)
	_, err := db.ExecContext(ctx, `CREATE FUNCTION reject_test_fingerprint() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.test_kind='fingerprint' THEN RAISE EXCEPTION 'synthetic companion failure'; END IF; RETURN NEW; END $$;
CREATE TRIGGER reject_test_fingerprint BEFORE INSERT ON intelligence_monitor_runs FOR EACH ROW EXECUTE FUNCTION reject_test_fingerprint()`)
	require.NoError(t, err)
	run := fingerprintRepositoryRun(plan, "pelican")
	require.NoError(t, repo.Enqueue(ctx, run, true), "fingerprint insertion errors cannot affect independent artwork")
	require.Error(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true))
	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_runs`).Scan(&count))
	require.Equal(t, 1, count, "failed fingerprint enqueue leaves the artwork task intact")
	stored, err := repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.FingerprintNextRunAt, "failed transaction does not consume the fingerprint schedule")
	_, err = db.ExecContext(ctx, `DROP TRIGGER reject_test_fingerprint ON intelligence_monitor_runs`)
	require.NoError(t, err)
	other := &intelligenceMonitorRepository{db: fingerprintRepositoryConnection(t, ctx, db)}
	errorsByCaller := make(chan error, 2)
	start := make(chan struct{})
	for _, r := range []*intelligenceMonitorRepository{repo, other} {
		go func(r *intelligenceMonitorRepository) {
			<-start
			errorsByCaller <- r.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true)
		}(r)
	}
	close(start)
	succeeded := 0
	for range 2 {
		err = <-errorsByCaller
		if err == nil {
			succeeded++
		} else {
			require.True(t, errors.Is(err, service.ErrIntelligenceNotFound) || errors.Is(err, service.ErrIntelligenceBusy), "%v", err)
		}
	}
	require.Equal(t, 1, succeeded)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_runs`).Scan(&count))
	require.Equal(t, 2, count, "racing schedulers produce exactly one fingerprint job")
	// Even a stale external due timestamp cannot accumulate same-kind work.
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET next_run_at=NOW(),fingerprint_next_run_at=NOW()`)
	require.NoError(t, err)
	due, err := repo.DuePlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, due)
	due, err = repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, due)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "pelican"), true), service.ErrIntelligenceBusy)
	require.ErrorIs(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true), service.ErrIntelligenceBusy)
}

func TestIntelligenceFingerprintPostgresIndependentCompletionAndGlobalWorkers(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Pair lifecycle", true, true)
	second := fingerprintRepositoryPlan(t, ctx, repo, "Second round", true, true)
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "pelican"), true))
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true))
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(second, "pelican"), true))
	first, err := repo.ClaimNext(ctx, "first-worker")
	require.NoError(t, err)
	otherPlan, err := repo.ClaimNext(ctx, "second-worker")
	require.NoError(t, err)
	require.Equal(t, "pelican", first.TestKind)
	require.Equal(t, "pelican", otherPlan.TestKind)
	require.Equal(t, second.ID, otherPlan.PlanID, "another plan uses the second worker while this plan's fingerprint waits")
	third, err := repo.ClaimNext(ctx, "third-worker")
	require.NoError(t, err)
	require.Nil(t, third, "the two-worker limit spans both test kinds")
	first.Status, first.HTML = "succeeded", "<html>artwork</html>"
	require.NoError(t, repo.CompleteRun(ctx, first))
	stored, err := repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.NextRunAt, "artwork starts its interval even while fingerprint remains queued")
	require.Equal(t, 97*time.Second, stored.NextRunAt.Sub(*stored.LastRunAt))
	require.Nil(t, stored.FingerprintNextRunAt)
	pelicanNext := *stored.NextRunAt
	companion, err := repo.ClaimNext(ctx, "fingerprint-worker")
	require.NoError(t, err)
	require.Equal(t, "fingerprint", companion.TestKind)
	require.Equal(t, first.PlanID, companion.PlanID)
	third, err = repo.ClaimNext(ctx, "fourth-worker")
	require.NoError(t, err)
	require.Nil(t, third, "one pelican and one fingerprint consume both global worker slots")
	companion.Status = "succeeded"
	companion.Fingerprint = &service.IntelligenceFingerprint{Verdict: "mismatch", MatchedModel: "gpt-6.2-sol"}
	companion.FingerprintDetail = &service.IntelligenceFingerprintDetail{LibraryVersion: "2026-12-22"}
	require.NoError(t, repo.CompleteRun(ctx, companion))
	detail, err := repo.GetRun(ctx, companion.ID)
	require.NoError(t, err)
	require.Equal(t, "succeeded", detail.Status, "a mismatch remains a completed comparison")
	require.Equal(t, companion.Fingerprint, detail.Fingerprint)
	require.Equal(t, companion.FingerprintDetail, detail.FingerprintDetail)
	require.Empty(t, detail.RequestKeyEncrypted)
	require.NotNil(t, detail.DurationMs)
	require.ErrorIs(t, repo.CompleteRun(ctx, companion), service.ErrIntelligenceNotFound, "a stale worker cannot complete twice")
	stored, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.NextRunAt)
	require.Equal(t, pelicanNext, *stored.NextRunAt, "fingerprint completion does not change the artwork countdown")
	require.NotNil(t, stored.FingerprintNextRunAt)
	require.Equal(t, 180*time.Second, stored.FingerprintNextRunAt.Sub(*stored.FingerprintLastRunAt))
	require.NoError(t, repo.ArchivePlan(ctx, plan.ID))
	detail, err = repo.GetRun(ctx, companion.ID)
	require.NoError(t, err)
	require.Equal(t, companion.Fingerprint, detail.Fingerprint, "archive preserves fingerprint results")
	require.Equal(t, companion.FingerprintDetail, detail.FingerprintDetail)
}

func TestIntelligenceFingerprintPostgresExpiryReschedulesOnlyItsKind(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Expiry lifecycle", true, true)
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "pelican"), true))
	require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, "fingerprint"), true))
	first, err := repo.ClaimNext(ctx, "expiring-worker")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET lease_until=NOW()-INTERVAL '1 minute' WHERE id=$1`, first.ID)
	require.NoError(t, err)
	require.NoError(t, repo.ExpireRuns(ctx))
	stored, err := repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.NextRunAt, "artwork expiry begins only its own interval")
	require.Equal(t, 97*time.Second, stored.NextRunAt.Sub(*stored.LastRunAt))
	pelicanNext := *stored.NextRunAt
	require.Nil(t, stored.FingerprintNextRunAt)
	companion, err := repo.ClaimNext(ctx, "expiring-fingerprint-worker")
	require.NoError(t, err)
	require.Equal(t, "fingerprint", companion.TestKind)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET lease_until=NOW()-INTERVAL '1 minute' WHERE id=$1`, companion.ID)
	require.NoError(t, err)
	require.NoError(t, repo.ExpireRuns(ctx))
	stored, err = repo.GetPlan(ctx, plan.ID)
	require.NoError(t, err)
	require.NotNil(t, stored.NextRunAt)
	require.Equal(t, pelicanNext, *stored.NextRunAt)
	require.NotNil(t, stored.FingerprintNextRunAt)
	require.Equal(t, 180*time.Second, stored.FingerprintNextRunAt.Sub(*stored.FingerprintLastRunAt))
	detail, err := repo.GetRun(ctx, companion.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", detail.Status)
	require.Nil(t, detail.Fingerprint, "lease expiry cannot produce a fingerprint verdict")
	require.Nil(t, detail.FingerprintDetail)
	require.Empty(t, detail.RequestKeyEncrypted)
}

func TestIntelligenceFingerprintPostgresIndependentRetentionAndLightweightLists(t *testing.T) {
	db, ctx := intelligenceMonitorTestDB(t)
	repo := &intelligenceMonitorRepository{db: db}
	_, err := db.ExecContext(ctx, `ALTER TABLE accounts ADD COLUMN name TEXT NOT NULL DEFAULT '',ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
ALTER TABLE upstream_targets ADD COLUMN name TEXT NOT NULL DEFAULT '',ADD COLUMN deleted_at TIMESTAMPTZ;
CREATE TABLE groups(id BIGINT PRIMARY KEY,name TEXT,deleted_at TIMESTAMPTZ)`)
	require.NoError(t, err)
	plan := fingerprintRepositoryPlan(t, ctx, repo, "Retained pairs", false, true)
	hidden := fingerprintRepositoryPlan(t, ctx, repo, "Fingerprint switched off", false, false)
	for _, id := range []int64{plan.ID, hidden.ID} {
		for _, seed := range []struct {
			kind  string
			count int
		}{{"pelican", 25}, {"fingerprint", 65}} {
			_, err = db.ExecContext(ctx, `INSERT INTO intelligence_monitor_runs(plan_id,plan_name,status,trigger,model,reasoning_effort,prompt,source_type,source_name,source_endpoint,api_mode,timeout_seconds,test_kind,html,raw_text,request_key_encrypted,created_at)
SELECT $1,'history',CASE WHEN i%2=0 THEN 'failed' ELSE 'succeeded' END,'manual','gpt-6-astra','high','fixture','external','source','','responses',600,$2::varchar,'<html>large art</html>','large raw','legacy-secret',NOW()-INTERVAL '1 day' FROM generate_series(1,$3) i`, id, seed.kind, seed.count)
			require.NoError(t, err)
		}
	}
	// Old active tasks survive both retention and the list's terminal cutoff.
	for _, kind := range []string{"pelican", "fingerprint"} {
		require.NoError(t, repo.Enqueue(ctx, fingerprintRepositoryRun(plan, kind), false))
	}
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET created_at=NOW()-INTERVAL '2 days' WHERE status='pending'`)
	require.NoError(t, err)
	require.NoError(t, repo.PruneRuns(ctx))
	for _, kind := range []string{"pelican", "fingerprint"} {
		expected := 11
		if kind == "fingerprint" {
			expected = 61
		}
		page, err := repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, TestKind: kind, Page: 1, PageSize: 100})
		require.NoError(t, err)
		require.Equal(t, int64(expected), page.Total)
		for _, run := range page.Items {
			require.Equal(t, kind, run.TestKind)
			require.Empty(t, run.HTML)
			require.Empty(t, run.RawText)
			require.Empty(t, run.RequestKeyEncrypted)
			if kind == "fingerprint" {
				require.Empty(t, run.Prompt)
				require.Empty(t, run.SourceSnapshot)
				require.Empty(t, run.NotesSnapshot)
			} else {
				require.NotEmpty(t, run.Prompt, "artwork summaries preserve existing fields")
			}
		}
	}
	data, err := repo.LoadPlanListData(ctx, []int64{plan.ID, hidden.ID, plan.ID, 0})
	require.NoError(t, err)
	require.Len(t, data.Runs[plan.ID], 11)
	require.Len(t, data.FingerprintRuns[plan.ID], 61)
	require.Equal(t, "pending", data.FingerprintRuns[plan.ID][0].Status)
	require.Equal(t, "fingerprint", data.FingerprintRuns[plan.ID][0].TestKind)
	require.Equal(t, "fixture", data.FingerprintRuns[plan.ID][0].RateSnapshot.Source)
	require.Equal(t, plan.Name, data.FingerprintRuns[plan.ID][0].SourceName)
	require.Empty(t, data.FingerprintRuns[plan.ID][0].Prompt)
	require.Empty(t, data.FingerprintRuns[plan.ID][0].SourceSnapshot)
	require.Empty(t, data.FingerprintRuns[plan.ID][0].NotesSnapshot)
	require.Equal(t, "private-schema-fixture", data.Runs[plan.ID][0].SourceSnapshot["source"])
	require.Equal(t, "private group", data.Runs[plan.ID][0].NotesSnapshot["group"])
	detail, err := repo.GetRun(ctx, data.FingerprintRuns[plan.ID][0].ID)
	require.NoError(t, err)
	require.Equal(t, service.IntelligenceMonitorFingerprintPrompt, detail.Prompt, "the detail endpoint retains the probe prompt")
	require.Equal(t, "private-schema-fixture", detail.SourceSnapshot["source"])
	require.Equal(t, "private group", detail.NotesSnapshot["group"])
	require.Equal(t, "fixture", detail.RateSnapshot.Source)
	require.Empty(t, data.FingerprintRuns[hidden.ID], "disabled plans do not load fingerprint history")
	for _, runs := range []map[int64][]*service.IntelligenceMonitorRun{data.Runs, data.FingerprintRuns} {
		for _, history := range runs {
			for _, run := range history {
				require.Empty(t, run.HTML)
				require.Empty(t, run.RawText)
				require.Empty(t, run.RequestKeyEncrypted)
				if run.TestKind == "fingerprint" {
					require.Empty(t, run.Prompt)
					require.Empty(t, run.SourceSnapshot)
					require.Empty(t, run.NotesSnapshot)
				}
			}
		}
	}
	// Completion and expiration each enforce the appropriate kind's cap.
	first, err := repo.ClaimNext(ctx, "retention-pelican")
	require.NoError(t, err)
	companion, err := repo.ClaimNext(ctx, "retention-fingerprint")
	require.NoError(t, err)
	require.Nil(t, companion, "a plan never runs both kinds concurrently")
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET created_at=NOW(),lease_until=NOW()-INTERVAL '1 minute' WHERE id=$1`, first.ID)
	require.NoError(t, err)
	require.NoError(t, repo.ExpireRuns(ctx))
	page, err := repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, Page: 1, PageSize: 100})
	require.NoError(t, err)
	require.Equal(t, int64(10), page.Total)
	companion, err = repo.ClaimNext(ctx, "retention-fingerprint")
	require.NoError(t, err)
	require.NotNil(t, companion)
	require.Equal(t, "fingerprint", companion.TestKind)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET created_at=NOW() WHERE id=$1`, companion.ID)
	require.NoError(t, err)
	companion.Status = "succeeded"
	companion.Fingerprint = &service.IntelligenceFingerprint{Verdict: "match", MatchedModel: companion.Model}
	companion.FingerprintDetail = &service.IntelligenceFingerprintDetail{LibraryVersion: "2026-12-22"}
	require.NoError(t, repo.CompleteRun(ctx, companion))
	page, err = repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &plan.ID, TestKind: "fingerprint", Page: 1, PageSize: 100})
	require.NoError(t, err)
	require.Equal(t, int64(60), page.Total)
	require.Equal(t, companion.ID, page.Items[0].ID)
	require.Equal(t, companion.Fingerprint, page.Items[0].Fingerprint)
	require.Nil(t, page.Items[0].FingerprintDetail)
	data, err = repo.LoadPlanListData(ctx, []int64{plan.ID})
	require.NoError(t, err)
	require.Equal(t, companion.Fingerprint, data.FingerprintRuns[plan.ID][0].Fingerprint)
	require.Nil(t, data.FingerprintRuns[plan.ID][0].FingerprintDetail)
	require.NoError(t, repo.ArchivePlan(ctx, hidden.ID))
	_, err = db.ExecContext(ctx, `INSERT INTO intelligence_monitor_runs(plan_id,plan_name,status,trigger,model,reasoning_effort,prompt,source_type,source_name,source_endpoint,api_mode,timeout_seconds,test_kind)
SELECT $1,'archived','failed','manual','gpt-6-astra','high','fixture','external','source','','responses',600,'fingerprint' FROM generate_series(1,3)`, hidden.ID)
	require.NoError(t, err)
	require.NoError(t, repo.PruneRuns(ctx))
	page, err = repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{PlanID: &hidden.ID, TestKind: "fingerprint", Page: 1, PageSize: 100})
	require.NoError(t, err)
	require.Equal(t, int64(60), page.Total, "archived plans keep the same fingerprint retention limit")
}
