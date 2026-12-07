package service

import (
	"context"
	"time"
)

// VideoSubmissionDiagnostic is an admin-only, read-only projection. The
// creation payload, keys and raw upstream response are deliberately excluded.
type VideoSubmissionDiagnostic struct {
	ID                   string     `json:"id"`
	Model                string     `json:"model"`
	AccountID            int64      `json:"account_id"`
	State                string     `json:"state"`
	BillingState         string     `json:"billing_state"`
	CreatedAt            time.Time  `json:"created_at"`
	SubmissionStarted    bool       `json:"submission_started"`
	SubmissionStartedAt  *time.Time `json:"submission_started_at,omitempty"`
	CompletedAt          *time.Time `json:"completed_at,omitempty"`
	UpstreamID           string     `json:"upstream_id,omitempty"`
	ErrorCode            string     `json:"error_code,omitempty"`
	SubmissionDiagnostic string     `json:"submission_diagnostic,omitempty"`
	SubmissionHTTPStatus *int       `json:"submission_http_status,omitempty"`
	SubmissionErrorCode  string     `json:"submission_error_code,omitempty"`
	SubmissionTraceID    string     `json:"submission_trace_id,omitempty"`
}

type VideoSubmissionDiagnosticsReader interface {
	GetVideoSubmissionDiagnostic(ctx context.Context, id string) (*VideoSubmissionDiagnostic, error)
}
