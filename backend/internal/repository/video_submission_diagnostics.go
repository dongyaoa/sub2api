package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func (r *seedanceQueueTaskStore) GetVideoSubmissionDiagnostic(ctx context.Context, id string) (*service.VideoSubmissionDiagnostic, error) {
	var task service.VideoSubmissionDiagnostic
	err := r.db.QueryRowContext(ctx, `
		SELECT id, model, account_id, state, billing_state, created_at, submission_started,
		       submission_started_at, completed_at, upstream_id, error_code,
		       submission_diagnostic, submission_http_status
		FROM seedance_queue_tasks
		WHERE id=$1 AND provider IN ('yy2img', 'yy2img_common')`, id).Scan(
		&task.ID, &task.Model, &task.AccountID, &task.State, &task.BillingState, &task.CreatedAt, &task.SubmissionStarted,
		&task.SubmissionStartedAt, &task.CompletedAt, &task.UpstreamID, &task.ErrorCode, &task.SubmissionDiagnostic, &task.SubmissionHTTPStatus,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrSeedanceQueueTaskNotFound
	}
	if err != nil {
		return nil, err
	}
	return &task, nil
}
