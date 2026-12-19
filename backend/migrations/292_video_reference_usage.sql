-- Persist the accepted reference-video rate separately from the generation
-- rate. Older jobs have no reference surcharge, including per-video jobs.
ALTER TABLE seedance_queue_tasks
    ADD COLUMN IF NOT EXISTS has_billable_reference BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS reference_seconds NUMERIC(20,9) NOT NULL DEFAULT 0 CHECK (reference_seconds >= 0),
    ADD COLUMN IF NOT EXISTS reference_base_price NUMERIC(20,10) NOT NULL DEFAULT 0 CHECK (reference_base_price >= 0),
    ADD COLUMN IF NOT EXISTS reference_unit_price NUMERIC(20,10) NOT NULL DEFAULT 0 CHECK (reference_unit_price >= 0);
