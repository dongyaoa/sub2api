-- Existing plans all included artwork. Preserve their switches, deadlines
-- and history. The plan's enabled flag continues to control scheduling only.
ALTER TABLE intelligence_monitor_plans
    ADD COLUMN IF NOT EXISTS pelican_enabled BOOLEAN NOT NULL DEFAULT TRUE;

ALTER TABLE intelligence_monitor_plans
    DROP CONSTRAINT IF EXISTS intelligence_monitor_plans_tests_check,
    ADD CONSTRAINT intelligence_monitor_plans_tests_check
        CHECK (pelican_enabled OR fingerprint_enabled);
