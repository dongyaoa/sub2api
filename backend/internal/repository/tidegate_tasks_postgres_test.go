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
	require.Empty(t, legacy.PricingTier)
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
	firstLease, err := stores[0].ClaimDue(ctx, "first-lease", time.Minute)
	require.NoError(t, err)
	require.Equal(t, saved.ID, firstLease.ID)
	require.False(t, firstLease.SubmissionStarted)
	require.NoError(t, stores[0].MarkSubmitting(ctx, firstLease))
	nothing, err := stores[1].ClaimDue(ctx, "other-lease", time.Minute)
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
	reclaimed, err := stores[1].ClaimDue(ctx, "restart-lease", time.Minute)
	require.NoError(t, err)
	require.Equal(t, saved.ID, reclaimed.ID)
	require.True(t, reclaimed.SubmissionStarted, "crash after possible upstream acceptance must remain distinguishable")
	require.Error(t, stores[0].MarkSubmitting(ctx, firstLease))
	require.Error(t, stores[0].SaveClaim(ctx, firstLease, 0))
	reclaimed.State, reclaimed.BillingState, reclaimed.Payload = "failed", "not_charged", nil
	require.NoError(t, stores[1].SaveClaim(ctx, reclaimed, 0))
	nothing, err = stores[0].ClaimDue(ctx, "terminal", time.Minute)
	require.NoError(t, err)
	require.Nil(t, nothing)
	_, err = stores[0].Create(ctx, newTask("after-failure", ""))
	require.NoError(t, err, "a failed generation releases its reserved balance")
	yy := newTask("yy", "yy-idem")
	yy.Provider, yy.BillingMode, yy.Resolution, yy.ReservedCost = "yy2img", service.BillingModeVideo, "2k", 0
	yy.GroupID = 29
	_, err = stores[0].Create(ctx, yy)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE seedance_queue_tasks SET billing_state='not_charged' WHERE id='after-failure'`)
	require.NoError(t, err)
	lease, err := stores[1].ClaimDue(ctx, "yy-lease", time.Minute)
	require.NoError(t, err)
	require.Equal(t, "yy", lease.ID)
	lease.State, lease.BillingState, lease.ErrorCode = "completed", "needs_review", "duration_unverified"
	lease.Progress, lease.UpstreamCreatedAt = 100, time.Now().Unix()
	require.NoError(t, stores[1].SaveClaim(ctx, lease, 0))
	review, err := stores[0].GetOwned(ctx, yy.UserID, yy.APIKeyID, yy.GroupID, yy.ID)
	require.NoError(t, err)
	require.Equal(t, "needs_review", review.BillingState)
	require.Equal(t, 100, review.Progress)
	require.Equal(t, "2k", review.Resolution)
	nothing, err = stores[0].ClaimDue(ctx, "no-resubmit", time.Minute)
	require.NoError(t, err)
	require.Nil(t, nothing)
}
