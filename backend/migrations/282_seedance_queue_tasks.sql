CREATE TABLE IF NOT EXISTS seedance_queue_tasks (
    id TEXT PRIMARY KEY,
    user_id BIGINT NOT NULL,
    api_key_id BIGINT NOT NULL,
    group_id BIGINT NOT NULL,
    account_id BIGINT NOT NULL,
    subscription_id BIGINT NOT NULL DEFAULT 0,
    model TEXT NOT NULL,
    billing_model TEXT NOT NULL,
    upstream_model TEXT NOT NULL,
    upstream_id TEXT NOT NULL DEFAULT '',
    submission_started BOOLEAN NOT NULL DEFAULT FALSE,
    idempotency_hash TEXT,
    payload_hash TEXT NOT NULL,
    payload BYTEA,
    reserved_cost NUMERIC(20,10) NOT NULL DEFAULT 0 CHECK (reserved_cost >= 0),
    base_price NUMERIC(20,10) NOT NULL CHECK (base_price >= 0),
    unit_price NUMERIC(20,10) NOT NULL CHECK (unit_price >= 0),
    rate_multiplier NUMERIC(20,10) NOT NULL CHECK (rate_multiplier >= 0),
    seconds TEXT NOT NULL DEFAULT '',
    size TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'queued'
        CHECK (state IN ('queued', 'in_progress', 'completed', 'failed')),
    billing_state TEXT NOT NULL DEFAULT 'pending'
        CHECK (billing_state IN ('pending', 'charged', 'not_charged')),
    error_message TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_until TIMESTAMPTZ,
    lease_token TEXT,
    retry_count INTEGER NOT NULL DEFAULT 0,
    UNIQUE (api_key_id, group_id, idempotency_hash)
);

CREATE INDEX IF NOT EXISTS idx_seedance_queue_tasks_due
ON seedance_queue_tasks (next_attempt_at, id) WHERE billing_state = 'pending';

CREATE INDEX IF NOT EXISTS idx_seedance_queue_tasks_user_pending
ON seedance_queue_tasks (user_id) WHERE billing_state = 'pending' AND reserved_cost > 0;
