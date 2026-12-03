-- Preserve the accepted duration/material tier separately from video resolution.
ALTER TABLE seedance_queue_tasks
    ADD COLUMN IF NOT EXISTS pricing_tier TEXT NOT NULL DEFAULT '';
