ALTER TABLE intelligence_monitor_plans
    DROP CONSTRAINT IF EXISTS intelligence_monitor_plans_model_check;

ALTER TABLE intelligence_monitor_plans
    ADD CONSTRAINT intelligence_monitor_plans_model_check CHECK (
        (model IN ('gpt-6-astra', 'gpt-6.1-sol', 'gpt-6.2-astra', 'gpt-6.2-sol', 'gpt-6.3-astra')
            AND api_mode IN ('responses', 'chat_completions'))
        OR (model COLLATE "C" ~ '^claude-[a-z0-9]+([.-][a-z0-9]+)*$'
            AND api_mode = 'messages' AND source_type IN ('upstream', 'external'))
    );
