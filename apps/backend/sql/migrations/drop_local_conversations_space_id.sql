-- Apply with the no-space conversation code. Back up id + space_id before running;
-- removed space values cannot be reconstructed for old unassociated conversations.
-- Does not remove conversations, messages, runs, or work-item associations.
BEGIN;
ALTER TABLE local_conversations DROP COLUMN IF EXISTS space_id;
COMMIT;
