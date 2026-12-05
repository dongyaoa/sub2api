-- Internal operator evidence. Pre-existing rows have no recorded attempt details.
ALTER TABLE seedance_queue_tasks
    ADD COLUMN IF NOT EXISTS submission_started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS submission_diagnostic VARCHAR(64) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS submission_http_status SMALLINT
        CHECK (submission_http_status BETWEEN 100 AND 599);
