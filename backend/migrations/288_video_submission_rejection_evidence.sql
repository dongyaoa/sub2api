-- Structured, operator-only correlation evidence. No response body or credential
-- is persisted in either field.
ALTER TABLE seedance_queue_tasks
    ADD COLUMN IF NOT EXISTS submission_error_code VARCHAR(128) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS submission_trace_id VARCHAR(128) NOT NULL DEFAULT '';

-- Older workers already recorded the create HTTP status and reservation state.
-- Mark only conclusive pre-acceptance rejections; leave indeterminate attempts,
-- transport failures and jobs with a provider task ID unchanged.
UPDATE seedance_queue_tasks SET error_code = 'video_submission_rejected'
WHERE error_code IN ('', 'video_generation_failed') AND state = 'failed' AND billing_state = 'not_charged'
  AND upstream_id = '' AND submission_started AND submission_diagnostic = 'upstream_http_error'
  AND submission_http_status BETWEEN 400 AND 499
  AND submission_http_status NOT IN (408, 425, 429);
