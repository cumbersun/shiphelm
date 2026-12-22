-- Run after 20261109_cosignal_research_deliveries.sql, before starting the updated backend.
-- Rename in place: preserve receipts, JSON responses, timestamps and uniqueness.
-- The retired workflow_research_launches table is deliberately untouched.
BEGIN;
SET LOCAL lock_timeout = '5s';
DO $$
BEGIN
    IF to_regclass('workflow_research_deliveries') IS NOT NULL THEN
        IF to_regclass('cosignal_research_deliveries') IS NOT NULL THEN
            RAISE EXCEPTION 'Both delivery tables exist; inspect them before migration. No data was merged or removed.';
        END IF;
        ALTER TABLE workflow_research_deliveries RENAME TO cosignal_research_deliveries;
    ELSIF to_regclass('cosignal_research_deliveries') IS NULL THEN
        RAISE EXCEPTION 'Delivery table missing; run 20261109_cosignal_research_deliveries.sql first.';
    END IF;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'cosignal_research_deliveries'::regclass AND conname = 'workflow_research_deliveries_pkey') THEN
        ALTER TABLE cosignal_research_deliveries RENAME CONSTRAINT workflow_research_deliveries_pkey TO cosignal_research_deliveries_pkey;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'cosignal_research_deliveries'::regclass AND conname = 'workflow_research_deliveries_idempotency_hash_key') THEN
        ALTER TABLE cosignal_research_deliveries RENAME CONSTRAINT workflow_research_deliveries_idempotency_hash_key TO cosignal_research_deliveries_idempotency_hash_key;
    END IF;
    IF EXISTS (SELECT 1 FROM pg_index WHERE indrelid = 'cosignal_research_deliveries'::regclass AND indexrelid = to_regclass('workflow_research_deliveries_step')) THEN
        ALTER INDEX workflow_research_deliveries_step RENAME TO cosignal_research_deliveries_step;
    END IF;
END $$;
COMMIT;
