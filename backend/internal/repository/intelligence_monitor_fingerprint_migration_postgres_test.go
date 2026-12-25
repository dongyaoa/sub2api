package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestIntelligenceFingerprintMigrationPostgresIsolatesRetiredRuns(t *testing.T) {
	db, ctx := intelligenceMonitorBeforeFingerprintDB(t)
	_, err := db.ExecContext(ctx, `
INSERT INTO settings(key,value) VALUES ('intelligence_monitor_concurrency','{"max_concurrency":12,"candy_max_concurrency":7}');
INSERT INTO intelligence_monitor_plans(id,name,source_type,created_by,enabled,next_run_at,candy_enabled,candy_interval_seconds,candy_last_run_at,candy_next_run_at) VALUES
 (1,'Enabled','external',1,TRUE,'2027-01-01T00:00:00Z',TRUE,600,NOW(),NOW()),
 (2,'Running','external',1,TRUE,NULL,TRUE,300,NULL,NULL),
 (3,'Paused','external',1,FALSE,NULL,FALSE,180,NULL,NULL);
INSERT INTO intelligence_monitor_runs(id,plan_id,plan_name,status,trigger,model,reasoning_effort,prompt,source_type,source_name,source_endpoint,api_mode,timeout_seconds,test_kind,raw_text,html,request_key_encrypted,lease_token,fingerprint,fingerprint_detail) VALUES
 (1,1,'Enabled','succeeded','manual','m','high','draw','external','source','','responses',600,'pelican','saved','<svg/>','','','"legacy"','[]'),
 (2,1,'Enabled','succeeded','manual','m','high','old','external','source','','responses',600,'candy','previous output','','','','{"passed":true}','[]'),
 (3,2,'Running','running','scheduled','m','high','old','external','source','','responses',600,'candy','','','secret','lease','{}','{}'),
 (4,3,'Paused','pending','manual','m','high','old','external','source','','responses',600,'candy','','','secret','','{}','{}');`)
	require.NoError(t, err)
	body, err := migrations.FS.ReadFile("294_intelligence_monitor_fingerprint.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(body))
	require.NoError(t, err)
	pelican, err := migrations.FS.ReadFile("295_intelligence_monitor_pelican_enabled.sql")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(pelican))
	require.NoError(t, err)

	repo := &intelligenceMonitorRepository{db: db}
	for id, interval := range map[int64]int{1: 600, 2: 300, 3: 180} {
		p, err := repo.GetPlan(ctx, id)
		require.NoError(t, err)
		require.Equal(t, id != 3, p.Enabled)
		require.True(t, p.PelicanEnabled, "all pre-existing plans included the artwork test")
		require.False(t, p.FingerprintEnabled)
		require.Equal(t, interval, p.FingerprintIntervalSeconds)
		require.Nil(t, p.FingerprintLastRunAt)
		require.Nil(t, p.FingerprintNextRunAt)
		if id == 1 {
			require.NotNil(t, p.NextRunAt)
			require.Equal(t, "2027-01-01T00:00:00Z", p.NextRunAt.UTC().Format(time.RFC3339))
		}
	}
	limits, err := repo.GetConcurrency(ctx)
	require.NoError(t, err)
	require.Equal(t, 12, limits.MaxConcurrency)
	require.Equal(t, 7, limits.FingerprintMaxConcurrency)
	require.Zero(t, limits.FingerprintRunning)
	require.Zero(t, limits.FingerprintPending)
	due, err := repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Empty(t, due)
	claimed, err := repo.ClaimNext(ctx, "worker")
	require.NoError(t, err)
	require.Nil(t, claimed)
	history, err := repo.ListRuns(ctx, service.IntelligenceMonitorRunQuery{TestKind: "fingerprint", Page: 1, PageSize: 60})
	require.NoError(t, err)
	require.Zero(t, history.Total)

	art, err := repo.GetRun(ctx, 1)
	require.NoError(t, err)
	require.Equal(t, "pelican", art.TestKind)
	require.Equal(t, "<svg/>", art.HTML)
	require.Equal(t, "saved", art.RawText)
	require.Nil(t, art.Fingerprint)
	require.Nil(t, art.FingerprintDetail)
	_, err = repo.GetRun(ctx, 2)
	require.ErrorIs(t, err, service.ErrIntelligenceNotFound)
	var n int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_legacy_runs
 WHERE NOT (snapshot ?| ARRAY['request_key_encrypted','lease_token','lease_until'])`).Scan(&n))
	require.Equal(t, 3, n)
	var output string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT snapshot->>'raw_text' FROM intelligence_monitor_legacy_runs WHERE id=2`).Scan(&output))
	require.Equal(t, "previous output", output)
	_, err = db.ExecContext(ctx, `DELETE FROM intelligence_monitor_plans WHERE id=2`)
	require.NoError(t, err)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM intelligence_monitor_legacy_runs WHERE plan_id=2`).Scan(&n))
	require.Zero(t, n, "permanent deletion must also purge the private legacy history")

	// Reapplying must not disable an administrator's new schedule.
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_plans SET fingerprint_enabled=TRUE,fingerprint_next_run_at=NOW() WHERE id=1`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, string(body))
	require.NoError(t, err)
	due, err = repo.DueFingerprintPlanIDs(ctx, 10)
	require.NoError(t, err)
	require.Equal(t, []int64{1}, due)
	_, err = db.ExecContext(ctx, `UPDATE intelligence_monitor_runs SET test_kind='candy' WHERE id=1`)
	require.Error(t, err)
}
