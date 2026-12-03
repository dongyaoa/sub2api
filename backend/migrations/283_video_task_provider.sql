-- Existing rows keep Tidegate's creation, retry and per-request settlement semantics.
ALTER TABLE seedance_queue_tasks
    ADD COLUMN IF NOT EXISTS provider TEXT NOT NULL DEFAULT 'tidegate',
    ADD COLUMN IF NOT EXISTS billing_mode TEXT NOT NULL DEFAULT 'per_request',
    ADD COLUMN IF NOT EXISTS resolution TEXT NOT NULL DEFAULT '720p',
    ADD COLUMN IF NOT EXISTS output_seconds NUMERIC(20,9) NOT NULL DEFAULT 0 CHECK (output_seconds >= 0),
    ADD COLUMN IF NOT EXISTS duration_source TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS upstream_progress INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS upstream_created_at BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS error_code TEXT NOT NULL DEFAULT '';
ALTER TABLE seedance_queue_tasks
    DROP CONSTRAINT IF EXISTS seedance_queue_tasks_billing_state_check;
ALTER TABLE seedance_queue_tasks
    ADD CONSTRAINT seedance_queue_tasks_billing_state_check
    CHECK (billing_state IN ('pending','charged','not_charged','needs_review'));
