-- Durable retry budget and idempotent receipts for in-run artifact registration.
-- Existing Runs keep NULL and continue using the legacy final-reply parser.
ALTER TABLE local_conversation_runs
    ADD COLUMN IF NOT EXISTS workflow_tool_state jsonb;
