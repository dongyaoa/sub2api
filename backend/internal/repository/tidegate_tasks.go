package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type seedanceQueueTaskStore struct {
	db *sql.DB
}

func NewSeedanceQueueTaskStore(db *sql.DB) service.SeedanceQueueTaskStore {
	return &seedanceQueueTaskStore{db: db}
}

const seedanceQueueColumns = `
	id, user_id, api_key_id, group_id, account_id, subscription_id,
	model, billing_model, upstream_model, upstream_id, COALESCE(idempotency_hash, ''),
	payload_hash, payload, reserved_cost, base_price, unit_price, rate_multiplier, seconds, size, state, billing_state, error_message,
	created_at, completed_at, COALESCE(lease_token, ''), retry_count, submission_started,
	provider, billing_mode, resolution, output_seconds, duration_source, upstream_progress, upstream_created_at, error_code, pricing_tier,
	submission_started_at, submission_diagnostic, COALESCE(submission_http_status,0), lease_until,
	submission_error_code, submission_trace_id,
	has_billable_reference, reference_seconds, reference_base_price, reference_unit_price`

func scanSeedanceQueueTask(row interface{ Scan(...any) error }) (*service.SeedanceQueueTask, error) {
	var task service.SeedanceQueueTask
	if err := row.Scan(&task.ID, &task.UserID, &task.APIKeyID, &task.GroupID, &task.AccountID, &task.SubscriptionID,
		&task.Model, &task.BillingModel, &task.UpstreamModel, &task.UpstreamID, &task.IdempotencyHash,
		&task.PayloadHash, &task.Payload, &task.ReservedCost, &task.BasePrice, &task.UnitPrice, &task.RateMultiplier,
		&task.Seconds, &task.Size, &task.State, &task.BillingState, &task.Error,
		&task.CreatedAt, &task.CompletedAt, &task.LeaseToken, &task.RetryCount, &task.SubmissionStarted,
		&task.Provider, &task.BillingMode, &task.Resolution, &task.OutputSeconds, &task.DurationSource,
		&task.Progress, &task.UpstreamCreatedAt, &task.ErrorCode, &task.PricingTier,
		&task.SubmissionStartedAt, &task.SubmissionDiagnostic, &task.SubmissionHTTPStatus, &task.LeaseUntil,
		&task.SubmissionErrorCode, &task.SubmissionTraceID,
		&task.HasBillableReference, &task.ReferenceSeconds, &task.ReferenceBasePrice, &task.ReferenceUnitPrice); err != nil {
		return nil, err
	}
	return &task, nil
}

func (r *seedanceQueueTaskStore) Create(ctx context.Context, task *service.SeedanceQueueTask) (*service.SeedanceQueueTask, error) {
	// DO UPDATE ... RETURNING observes the existing row even if its creator
	// committed during this statement. Never change its account or payload.
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	saved, err := scanSeedanceQueueTask(tx.QueryRowContext(ctx, `
		INSERT INTO seedance_queue_tasks
			(id, user_id, api_key_id, group_id, account_id, subscription_id,
			 model, billing_model, upstream_model, idempotency_hash, payload_hash, payload, reserved_cost, seconds, size,
			 base_price, unit_price, rate_multiplier, provider, billing_mode, resolution, pricing_tier,
			 has_billable_reference, reference_base_price, reference_unit_price, reference_seconds)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12,$13,$14,$15,$16,$17,$18,
			COALESCE(NULLIF($19,''),'tidegate'),COALESCE(NULLIF($20,''),'per_request'),COALESCE(NULLIF($21,''),'720p'),$22,$23,$24,$25,$26)
		ON CONFLICT (api_key_id, group_id, idempotency_hash) DO UPDATE
		SET idempotency_hash = EXCLUDED.idempotency_hash
		RETURNING `+seedanceQueueColumns,
		task.ID, task.UserID, task.APIKeyID, task.GroupID, task.AccountID, task.SubscriptionID,
		task.Model, task.BillingModel, task.UpstreamModel, task.IdempotencyHash,
		task.PayloadHash, task.Payload, task.ReservedCost, task.Seconds, task.Size, task.BasePrice, task.UnitPrice,
		task.RateMultiplier, task.Provider, task.BillingMode, task.Resolution, task.PricingTier,
		task.HasBillableReference, task.ReferenceBasePrice, task.ReferenceUnitPrice, task.ReferenceSeconds))
	if err != nil {
		return nil, err
	}
	if saved.ID == task.ID && task.ReservedCost > 0 {
		// Serialize admissions against this owner's balance and other queue
		// reservations. Client idempotency replays do not require new funds.
		var balance string
		if err := tx.QueryRowContext(ctx, `SELECT balance FROM users WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, task.UserID).Scan(&balance); err != nil {
			return nil, err
		}
		var enough bool
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(reserved_cost),0) <= $2::numeric
			FROM seedance_queue_tasks WHERE user_id=$1 AND billing_state='pending' AND reserved_cost>0`, task.UserID, balance).Scan(&enough); err != nil {
			return nil, err
		}
		if !enough {
			return nil, service.ErrInsufficientBalance
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return saved, nil
}

func (r *seedanceQueueTaskStore) FindReplay(ctx context.Context, userID, keyID, groupID int64, idemHashes []string) (*service.SeedanceQueueTask, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+seedanceQueueColumns+` FROM seedance_queue_tasks
		WHERE user_id=$1 AND api_key_id=$2 AND group_id=$3 AND idempotency_hash=ANY($4::text[]) LIMIT 2`, userID, keyID, groupID, pq.Array(idemHashes))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	task, err := scanSeedanceQueueTask(rows)
	if err != nil {
		return nil, err
	}
	if rows.Next() {
		// The legacy key was used for distinct provider-specific requests in
		// this group. Never return a different task or submit an additional one.
		return nil, service.ErrSeedanceQueueIdempotencyConflict
	}
	return task, rows.Err()
}

func (r *seedanceQueueTaskStore) GetOwned(ctx context.Context, userID, keyID, groupID int64, id string) (*service.SeedanceQueueTask, error) {
	task, err := scanSeedanceQueueTask(r.db.QueryRowContext(ctx,
		`SELECT `+seedanceQueueColumns+` FROM seedance_queue_tasks
		WHERE user_id=$1 AND api_key_id=$2 AND group_id=$3 AND id=$4`, userID, keyID, groupID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSeedanceQueueTaskNotFound
	}
	return task, err
}

func (r *seedanceQueueTaskStore) ClaimDue(ctx context.Context, token string, lease, yyCreateLease time.Duration) (*service.SeedanceQueueTask, error) {
	task, err := scanSeedanceQueueTask(r.db.QueryRowContext(ctx, `
		UPDATE seedance_queue_tasks
		SET lease_token=$1, lease_until=NOW() + (CASE
			WHEN provider IN ('yy2img','yy2img_common','haoji','across') AND NOT submission_started AND upstream_id=''
			THEN GREATEST($2::bigint,$3::bigint) ELSE $2::bigint END) * interval '1 millisecond'
		WHERE id = (SELECT id FROM seedance_queue_tasks
			WHERE billing_state='pending' AND next_attempt_at <= NOW()
				AND (lease_until IS NULL OR lease_until <= NOW())
			ORDER BY next_attempt_at, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING `+seedanceQueueColumns, token, lease.Milliseconds(), yyCreateLease.Milliseconds()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return task, err
}

func (r *seedanceQueueTaskStore) MarkSubmitting(ctx context.Context, task *service.SeedanceQueueTask) error {
	res, err := r.db.ExecContext(ctx, `UPDATE seedance_queue_tasks SET submission_started=TRUE, submission_started_at=COALESCE(submission_started_at,NOW())
		WHERE id=$1 AND lease_token=$2 AND lease_until>NOW()`, task.ID, task.LeaseToken)
	return seedanceClaimUpdated(res, err)
}

func (r *seedanceQueueTaskStore) SaveClaim(ctx context.Context, task *service.SeedanceQueueTask, delay time.Duration) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE seedance_queue_tasks
		SET state=$3, billing_state=$4, upstream_id=$5, error_message=$6, completed_at=$7,
			payload=$8, retry_count=$9, next_attempt_at=NOW() + $10::bigint * interval '1 millisecond',
			lease_token=NULL, lease_until=NULL, output_seconds=$11, duration_source=$12,
			upstream_progress=$13, upstream_created_at=$14, error_code=$15,
			submission_diagnostic=$16, submission_http_status=NULLIF($17,0),
			submission_error_code=$18, submission_trace_id=$19, reference_seconds=$20
		WHERE id=$1 AND lease_token=$2 AND lease_until>NOW()`,
		task.ID, task.LeaseToken, task.State, task.BillingState, task.UpstreamID, task.Error, task.CompletedAt,
		task.Payload, task.RetryCount, delay.Milliseconds(), task.OutputSeconds, task.DurationSource,
		task.Progress, task.UpstreamCreatedAt, task.ErrorCode, task.SubmissionDiagnostic, task.SubmissionHTTPStatus,
		task.SubmissionErrorCode, task.SubmissionTraceID, task.ReferenceSeconds)
	return seedanceClaimUpdated(res, err)
}

func seedanceClaimUpdated(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return service.ErrVideoTaskLeaseLost
	}
	return err
}
