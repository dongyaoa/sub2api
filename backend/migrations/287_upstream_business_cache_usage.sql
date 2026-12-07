-- Raw upstream token counts are independent of any local billing adjustments.
-- All three columns are nullable, with no default and no backfill: old logs
-- cannot distinguish an explicitly reported zero from a missing counter.
-- No extra index or ledger trigger is needed on the usage write path.
ALTER TABLE usage_logs
    ADD COLUMN IF NOT EXISTS upstream_cache_business BOOLEAN,
    ADD COLUMN IF NOT EXISTS upstream_prompt_tokens BIGINT,
    ADD COLUMN IF NOT EXISTS upstream_cache_read_tokens BIGINT;
