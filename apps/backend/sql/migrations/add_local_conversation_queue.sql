-- Persistent queue controls; failures pause successors in the same transaction.
ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS queue_paused BOOLEAN NOT NULL DEFAULT false;
CREATE OR REPLACE FUNCTION pause_local_conversation_queue() RETURNS trigger AS $$
BEGIN
    IF NEW.status IN ('failed','stopped','interrupted') AND OLD.status IS DISTINCT FROM NEW.status THEN
        UPDATE local_conversations SET queue_paused=true, state_version=state_version+1, updated_at=now() WHERE id=NEW.conversation_id;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
DROP TRIGGER IF EXISTS local_run_pause_queue ON local_conversation_runs;
CREATE TRIGGER local_run_pause_queue AFTER UPDATE OF status ON local_conversation_runs
FOR EACH ROW EXECUTE FUNCTION pause_local_conversation_queue();
