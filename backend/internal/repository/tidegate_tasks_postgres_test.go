package repository

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestSeedanceQueuePostgresLedger(t *testing.T) {
	dsn := os.Getenv("UPSTREAM_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("UPSTREAM_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	schema := "seedance_queue_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	defer db.Close()
	_, err = db.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`)
	require.NoError(t, err)
	defer func() { _, _ = db.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`) }()
	searchPath := `SET search_path TO "` + schema + `"`
	_, err = db.ExecContext(ctx, searchPath)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("282_seedance_queue_tasks.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO seedance_queue_tasks
		(id,user_id,api_key_id,group_id,account_id,model,billing_model,upstream_model,payload_hash,
		 base_price,unit_price,rate_multiplier,billing_state,state)
		VALUES ('legacy',1,2,3,4,'seedance-2.5','seedance-2.5','seedance-2.5','legacy',0.5,0.5,1,'charged','completed')`)
	require.NoError(t, err)
	migration, err = migrations.FS.ReadFile("283_video_task_provider.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	migration, err = migrations.FS.ReadFile("285_video_task_pricing_tier.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO seedance_queue_tasks
		(id,user_id,api_key_id,group_id,account_id,model,billing_model,upstream_model,payload_hash,
		 base_price,unit_price,rate_multiplier,provider,billing_state,state,error_code,submission_started)
		VALUES ('yy-legacy',1,2,3,4,'seedance-2.5','seedance-2.5','seedance-2.5','legacy',0.5,0.5,1,'yy2img','needs_review','failed','submission_unknown',TRUE)`)
	require.NoError(t, err)
	migration, err = migrations.FS.ReadFile("286_video_submission_diagnostics.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO seedance_queue_tasks
		(id,user_id,api_key_id,group_id,account_id,model,billing_model,upstream_model,payload_hash,base_price,unit_price,rate_multiplier,
		 provider,billing_state,state,submission_started,submission_diagnostic,submission_http_status,error_message)
		VALUES ('yy-rejected',1,2,3,4,'magi-2','magi-2','magi-2','historical',0.5,0.5,1,'yy2img_common','not_charged','failed',TRUE,'upstream_http_error',422,'error code: InvalidMaterial; trace_id: trace-old-123')`)
	require.NoError(t, err)
	migration, err = migrations.FS.ReadFile("288_video_submission_rejection_evidence.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	migration, err = migrations.FS.ReadFile("292_video_reference_usage.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.ExecContext(ctx, string(migration))
		require.NoError(t, err)
	}
	_, err = db.ExecContext(ctx, `CREATE TABLE users(id bigint PRIMARY KEY, balance numeric, deleted_at timestamptz);
		INSERT INTO users(id,balance) VALUES(31,1.00)`)
	require.NoError(t, err)
	peer, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer peer.Close()
	peer.SetMaxOpenConns(1)
	_, err = peer.ExecContext(ctx, searchPath)
	require.NoError(t, err)
	stores := []service.SeedanceQueueTaskStore{NewSeedanceQueueTaskStore(db), NewSeedanceQueueTaskStore(peer)}
	legacy, err := stores[0].GetOwned(ctx, 1, 2, 3, "legacy")
	require.NoError(t, err)
	require.Equal(t, "tidegate", legacy.Provider)
	require.Equal(t, service.BillingModePerRequest, legacy.BillingMode)
	require.False(t, legacy.HasBillableReference)
	require.Zero(t, legacy.ReferenceBasePrice)
	require.Zero(t, legacy.ReferenceUnitPrice)
	require.Zero(t, legacy.ReferenceSeconds)
	require.Empty(t, legacy.PricingTier)
	require.Nil(t, legacy.SubmissionStartedAt)
	require.Empty(t, legacy.SubmissionDiagnostic)
	require.Zero(t, legacy.SubmissionHTTPStatus)
	diagnostics := stores[0].(service.VideoSubmissionDiagnosticsReader)
	rejected, err := diagnostics.GetVideoSubmissionDiagnostic(ctx, "yy-rejected")
	require.NoError(t, err)
	require.Equal(t, service.VideoSubmissionRejectedCode, rejected.ErrorCode)
	require.Equal(t, "InvalidMaterial", rejected.SubmissionErrorCode)
	require.Equal(t, "trace-old-123", rejected.SubmissionTraceID)
	_, err = diagnostics.GetVideoSubmissionDiagnostic(ctx, legacy.ID)
	require.ErrorIs(t, err, service.ErrSeedanceQueueTaskNotFound)
	oldYY, err := diagnostics.GetVideoSubmissionDiagnostic(ctx, "yy-legacy")
	require.NoError(t, err)
	require.True(t, oldYY.SubmissionStarted)
	require.Equal(t, "submission_unknown", oldYY.ErrorCode)
	require.Nil(t, oldYY.SubmissionStartedAt)
	require.Nil(t, oldYY.SubmissionHTTPStatus)
	require.Empty(t, oldYY.SubmissionDiagnostic)
	newTask := func(id, idem string) *service.SeedanceQueueTask {
		return &service.SeedanceQueueTask{ID: id, UserID: 31, APIKeyID: 21, GroupID: 11, AccountID: 7,
			Model: "seedance-2.5", BillingModel: "seedance-2.5", UpstreamModel: "seedance-2.5",
			IdempotencyHash: idem, PayloadHash: "payload", Payload: []byte("{}"), ReservedCost: 0.75, Seconds: "4", Size: "1280x720"}
	}
	// Concurrent requests totalling 1.50 against 1.00 can admit only one task.
	var wg sync.WaitGroup
	var results [2]*service.SeedanceQueueTask
	var errs [2]error
	for i, id := range []string{"first", "second"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = stores[i].Create(ctx, newTask(id, id))
		}()
	}
	wg.Wait()
	var saved *service.SeedanceQueueTask
	for i, task := range results {
		if task == nil {
			require.ErrorIs(t, errs[i], service.ErrInsufficientBalance)
		} else {
			require.NoError(t, errs[i])
			require.Nil(t, saved)
			saved = task
		}
	}
	require.NotNil(t, saved)
	require.Equal(t, "queued", saved.State)
	replayed, err := stores[1].Create(ctx, newTask("replay", saved.IdempotencyHash))
	require.NoError(t, err)
	require.Equal(t, saved.ID, replayed.ID)
	for _, owner := range [][3]int64{{32, 21, 11}, {31, 22, 11}, {31, 21, 12}} {
		_, err := stores[0].GetOwned(ctx, owner[0], owner[1], owner[2], saved.ID)
		require.ErrorIs(t, err, service.ErrSeedanceQueueTaskNotFound)
	}
	firstLease, err := stores[0].ClaimDue(ctx, "first-lease", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Equal(t, saved.ID, firstLease.ID)
	require.False(t, firstLease.SubmissionStarted)
	require.NoError(t, stores[0].MarkSubmitting(ctx, firstLease))
	nothing, err := stores[1].ClaimDue(ctx, "other-lease", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Nil(t, nothing)
	common := newTask("yy-common", "common-idem")
	common.Provider, common.BillingMode = "yy2img_common", service.BillingModePerRequest
	common.Resolution, common.PricingTier, common.ReservedCost = "1080p", "premium", 0
	common.GroupID = 30
	_, err = stores[0].Create(ctx, common)
	require.NoError(t, err)
	persisted, err := stores[1].GetOwned(ctx, common.UserID, common.APIKeyID, common.GroupID, common.ID)
	require.NoError(t, err)
	require.Equal(t, "premium", persisted.PricingTier)
	require.Equal(t, "1080p", persisted.Resolution)
	_, err = db.ExecContext(ctx, `UPDATE seedance_queue_tasks SET billing_state='not_charged' WHERE id=$1`, common.ID)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE seedance_queue_tasks SET lease_until=NOW()-interval '1 second' WHERE id=$1`, saved.ID)
	require.NoError(t, err)
	reclaimed, err := stores[1].ClaimDue(ctx, "restart-lease", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Equal(t, saved.ID, reclaimed.ID)
	require.True(t, reclaimed.SubmissionStarted, "crash after possible upstream acceptance must remain distinguishable")
	require.NotNil(t, reclaimed.SubmissionStartedAt)
	require.Error(t, stores[0].MarkSubmitting(ctx, firstLease))
	require.Error(t, stores[0].SaveClaim(ctx, firstLease, 0))
	reclaimed.State, reclaimed.BillingState, reclaimed.Payload = "failed", "not_charged", nil
	require.NoError(t, stores[1].SaveClaim(ctx, reclaimed, 0))
	nothing, err = stores[0].ClaimDue(ctx, "terminal", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Nil(t, nothing)

	// Capture the reference tariff at admission. A worker on another connection
	// records fractional usage without changing the accepted prices.
	for _, tc := range []struct {
		provider, model string
		mode            service.BillingMode
	}{
		{"haoji", "happywan", service.BillingModePerRequest},
		{"across", "happywanJM", service.BillingModeVideo},
	} {
		t.Run(tc.provider+" reference usage", func(t *testing.T) {
			task := newTask(tc.provider+"-ref", tc.provider+"-idem")
			task.Model, task.BillingModel, task.UpstreamModel = tc.model, tc.model, tc.model
			task.Provider, task.BillingMode, task.Resolution = tc.provider, tc.mode, "720p"
			task.HasBillableReference = true
			if tc.provider == "across" {
				task.ReferenceSeconds = 8
			}
			task.ReferenceBasePrice, task.ReferenceUnitPrice = 0.09, 0.135
			created, err := stores[0].Create(ctx, task)
			require.NoError(t, err)
			require.True(t, created.HasBillableReference)
			require.Equal(t, task.ReferenceBasePrice, created.ReferenceBasePrice)
			require.Equal(t, task.ReferenceUnitPrice, created.ReferenceUnitPrice)
			require.Equal(t, task.ReferenceSeconds, created.ReferenceSeconds)

			claimed, err := stores[1].ClaimDue(ctx, tc.provider+"-lease", time.Minute, 6*time.Minute)
			require.NoError(t, err)
			require.NotNil(t, claimed)
			require.Equal(t, task.ID, claimed.ID)
			require.Greater(t, time.Until(*claimed.LeaseUntil), 5*time.Minute)
			require.NoError(t, stores[1].MarkSubmitting(ctx, claimed))
			claimed.State, claimed.BillingState = "completed", "charged"
			claimed.ReferenceSeconds = 3.125
			require.NoError(t, stores[1].SaveClaim(ctx, claimed, 0))
			persisted, err := stores[0].GetOwned(ctx, task.UserID, task.APIKeyID, task.GroupID, task.ID)
			require.NoError(t, err)
			require.Equal(t, tc.provider, persisted.Provider)
			require.True(t, persisted.HasBillableReference)
			require.Equal(t, task.ReferenceBasePrice, persisted.ReferenceBasePrice)
			require.Equal(t, task.ReferenceUnitPrice, persisted.ReferenceUnitPrice)
			require.Equal(t, claimed.ReferenceSeconds, persisted.ReferenceSeconds)
		})
	}

	_, err = stores[0].Create(ctx, newTask("after-failure", ""))
	require.NoError(t, err, "a failed generation releases its reserved balance")
	yy := newTask("yy", "yy-idem")
	yy.Provider, yy.BillingMode, yy.Resolution, yy.ReservedCost = "yy2img", service.BillingModeVideo, "2k", 0
	yy.GroupID = 29
	_, err = stores[0].Create(ctx, yy)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE seedance_queue_tasks SET billing_state='not_charged' WHERE id='after-failure'`)
	require.NoError(t, err)
	lease, err := stores[1].ClaimDue(ctx, "yy-lease", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Equal(t, "yy", lease.ID)
	require.Greater(t, time.Until(*lease.LeaseUntil), 5*time.Minute)
	require.NoError(t, stores[1].MarkSubmitting(ctx, lease))
	lease.SubmissionDiagnostic, lease.SubmissionHTTPStatus = "upstream_http_error", 503
	lease.State, lease.BillingState, lease.ErrorCode = "completed", "needs_review", "duration_unverified"
	lease.Progress, lease.UpstreamCreatedAt = 100, time.Now().Unix()
	require.NoError(t, stores[1].SaveClaim(ctx, lease, 0))
	review, err := stores[0].GetOwned(ctx, yy.UserID, yy.APIKeyID, yy.GroupID, yy.ID)
	require.NoError(t, err)
	require.Equal(t, "needs_review", review.BillingState)
	require.NotNil(t, review.SubmissionStartedAt)
	require.Equal(t, "upstream_http_error", review.SubmissionDiagnostic)
	require.Equal(t, 503, review.SubmissionHTTPStatus)
	admin, err := diagnostics.GetVideoSubmissionDiagnostic(ctx, yy.ID)
	require.NoError(t, err)
	require.Equal(t, "upstream_http_error", admin.SubmissionDiagnostic)
	require.NotNil(t, admin.SubmissionHTTPStatus)
	require.Equal(t, 503, *admin.SubmissionHTTPStatus)
	require.NotNil(t, admin.SubmissionStartedAt)
	require.True(t, admin.SubmissionStarted)
	require.Equal(t, 100, review.Progress)
	require.Equal(t, "2k", review.Resolution)
	nothing, err = stores[0].ClaimDue(ctx, "no-resubmit", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Nil(t, nothing)

	newRejection := newTask("yy-rejected-new", "idempotent-rejection")
	newRejection.Provider, newRejection.ReservedCost = "yy2img_common", 0
	_, err = stores[0].Create(ctx, newRejection)
	require.NoError(t, err)
	claimedRejection, err := stores[1].ClaimDue(ctx, "rejection-lease", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Equal(t, newRejection.ID, claimedRejection.ID)
	require.NoError(t, stores[1].MarkSubmitting(ctx, claimedRejection))
	claimedRejection.State, claimedRejection.BillingState, claimedRejection.ErrorCode = "failed", "not_charged", service.VideoSubmissionRejectedCode
	claimedRejection.SubmissionHTTPStatus, claimedRejection.SubmissionDiagnostic = 400, "upstream_http_error"
	claimedRejection.SubmissionErrorCode, claimedRejection.SubmissionTraceID = "fail_to_fetch_task", "request-4db7"
	require.NoError(t, stores[1].SaveClaim(ctx, claimedRejection, 0))
	written, err := diagnostics.GetVideoSubmissionDiagnostic(ctx, newRejection.ID)
	require.NoError(t, err)
	require.Equal(t, "fail_to_fetch_task", written.SubmissionErrorCode)
	require.Equal(t, "request-4db7", written.SubmissionTraceID)

	// Manual recovery only after the operator verifies the original upstream
	// ID against the original account, model and submit time. It remains a
	// started submission, so the worker's next network step is a status GET.
	recoverSQL := `UPDATE seedance_queue_tasks SET upstream_id=$1,state='queued',billing_state='pending',
		error_code='',error_message='',completed_at=NULL,retry_count=0,next_attempt_at=NOW()
		WHERE id=$2 AND provider='yy2img' AND account_id=$3 AND upstream_model=$4 AND submission_started
		AND state='failed' AND billing_state='needs_review' AND error_code='submission_unknown'
		AND upstream_id='' AND lease_token IS NULL`
	for _, want := range []int64{1, 0} {
		result, err := db.ExecContext(ctx, recoverSQL, "verified-task", "yy-legacy", 4, "seedance-2.5")
		require.NoError(t, err)
		n, err := result.RowsAffected()
		require.NoError(t, err)
		require.Equal(t, want, n)
	}
	resumed, err := stores[1].ClaimDue(ctx, "recovered-poll", time.Minute, 6*time.Minute)
	require.NoError(t, err)
	require.Equal(t, "verified-task", resumed.UpstreamID)
	require.True(t, resumed.SubmissionStarted)
	require.Less(t, time.Until(*resumed.LeaseUntil), 2*time.Minute)
	// A retry checks the old per-provider digests and the new common digest
	// against the same owner. If multiple legacy jobs used that key in one
	// group, refuse to guess between them.
	old := newTask("historical-replay", "hash-old-yy")
	old.Provider, old.GroupID, old.ReservedCost = "yy2img", 52, 0
	_, err = stores[0].Create(ctx, old)
	require.NoError(t, err)
	digests := []string{"hash-unified", "hash-old-yy", "hash-old-common"}
	found, err := stores[1].FindReplay(ctx, old.UserID, old.APIKeyID, old.GroupID, digests)
	require.NoError(t, err)
	require.Equal(t, old.ID, found.ID)
	found, err = stores[1].FindReplay(ctx, old.UserID+1, old.APIKeyID, old.GroupID, digests)
	require.NoError(t, err)
	require.Nil(t, found)
	old.ID, old.Provider, old.IdempotencyHash = "historical-collision", "yy2img_common", "hash-old-common"
	_, err = stores[0].Create(ctx, old)
	require.NoError(t, err)
	_, err = stores[1].FindReplay(ctx, old.UserID, old.APIKeyID, old.GroupID, digests)
	require.ErrorIs(t, err, service.ErrSeedanceQueueIdempotencyConflict)
}
