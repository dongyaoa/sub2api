-- The released migration 287 is immutable. Remove only its diagnostic
-- counters; ordinary usage/cache billing columns and usage history are kept.
ALTER TABLE usage_logs
    DROP COLUMN IF EXISTS upstream_cache_business,
    DROP COLUMN IF EXISTS upstream_prompt_tokens,
    DROP COLUMN IF EXISTS upstream_cache_read_tokens;
