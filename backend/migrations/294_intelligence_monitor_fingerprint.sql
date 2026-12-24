-- A fingerprint check can issue multiple paid requests. Retain the configured
-- cadence, but require explicit opt-in and start with an empty execution history.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_schema=current_schema() AND table_name='intelligence_monitor_plans'
          AND column_name='candy_enabled'
    ) THEN
        ALTER TABLE intelligence_monitor_plans RENAME COLUMN candy_interval_seconds TO fingerprint_interval_seconds;
        ALTER TABLE intelligence_monitor_plans RENAME CONSTRAINT intelligence_monitor_plans_candy_interval_check
            TO intelligence_monitor_plans_fingerprint_interval_check;
        ALTER TABLE intelligence_monitor_plans
            DROP COLUMN candy_enabled,
            DROP COLUMN candy_last_run_at,
            DROP COLUMN candy_next_run_at,
            ADD COLUMN fingerprint_enabled BOOLEAN NOT NULL DEFAULT FALSE,
            ADD COLUMN fingerprint_last_run_at TIMESTAMPTZ,
            ADD COLUMN fingerprint_next_run_at TIMESTAMPTZ;
    END IF;
END $$;
CREATE INDEX IF NOT EXISTS idx_intelligence_plans_fingerprint_due
    ON intelligence_monitor_plans(fingerprint_next_run_at) WHERE enabled AND fingerprint_enabled AND deleted_at IS NULL;

-- Isolate existing results from the live queue and history. Even installations
-- containing experimental comparison data must start with no fingerprint hits.
-- Permanent plan deletion also removes its archived rows.
CREATE TABLE IF NOT EXISTS intelligence_monitor_legacy_runs (
    id BIGINT PRIMARY KEY,
    plan_id BIGINT NOT NULL REFERENCES intelligence_monitor_plans(id) ON DELETE CASCADE,
    snapshot JSONB NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_intelligence_monitor_legacy_plan ON intelligence_monitor_legacy_runs(plan_id);

WITH retired AS (
    DELETE FROM intelligence_monitor_runs WHERE test_kind='candy' RETURNING *
)
INSERT INTO intelligence_monitor_legacy_runs(id, plan_id, snapshot)
    SELECT id, plan_id, to_jsonb(retired) - 'request_key_encrypted' - 'lease_token' - 'lease_until' FROM retired;

DROP INDEX IF EXISTS idx_intelligence_runs_candy_regrade;
ALTER TABLE intelligence_monitor_runs
    DROP COLUMN IF EXISTS correct,
    DROP COLUMN IF EXISTS answer,
    DROP COLUMN IF EXISTS candy_grade_version,
    DROP CONSTRAINT IF EXISTS intelligence_monitor_runs_test_kind_check;
ALTER TABLE intelligence_monitor_runs ADD CONSTRAINT intelligence_monitor_runs_test_kind_check
    CHECK (test_kind IN ('pelican', 'fingerprint'));

-- Only the concurrency setting changes. Avoid parsing unrelated settings.
UPDATE settings
SET value = replace(value, '"candy_max_concurrency"', '"fingerprint_max_concurrency"')
WHERE key='intelligence_monitor_concurrency' AND strpos(value, '"candy_max_concurrency"') > 0;
