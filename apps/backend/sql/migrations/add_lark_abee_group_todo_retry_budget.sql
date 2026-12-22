-- Apply before the bounded retry worker. Missing legacy counters inherit attempt_count.
ALTER TABLE lark_abee_group_todo_resource_retries ADD COLUMN IF NOT EXISTS source_attempts jsonb NOT NULL DEFAULT '{}'::jsonb;

ALTER TABLE lark_abee_group_todo_runs ADD COLUMN IF NOT EXISTS inference_attempt_count integer NOT NULL DEFAULT 0;
