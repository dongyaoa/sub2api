-- Consolidate the custom API-key relay switch under the upstream key.
-- Preserve an existing official override, including an explicit false.
-- Never convert a string, missing value or OAuth account into an opt-in.
WITH migrated AS (
    UPDATE accounts
    SET extra = (extra - 'openai_video_read_forward_enabled') ||
        CASE
            WHEN extra ? 'codex_video_read_bridge' THEN '{}'::jsonb
            WHEN extra->'openai_video_read_forward_enabled' = 'true'::jsonb
                AND btrim(COALESCE(credentials->>'base_url', '')) <> ''
                AND btrim(credentials->>'base_url') !~* '^https?://api[.]openai[.]com[.]?(:[0-9]+)?([/?#]|$)'
                THEN '{"codex_video_read_bridge":true}'::jsonb
            ELSE '{"codex_video_read_bridge":false}'::jsonb
        END,
        updated_at = NOW()
    WHERE platform = 'openai' AND type = 'apikey'
      AND extra ? 'openai_video_read_forward_enabled'
    RETURNING id
)
INSERT INTO scheduler_outbox (event_type, account_id)
SELECT 'account_changed', id FROM migrated;
