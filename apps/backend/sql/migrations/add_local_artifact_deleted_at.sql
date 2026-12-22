-- Tombstones prevent historical event backfill from recreating removed records.
ALTER TABLE local_conversation_artifacts ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ;
