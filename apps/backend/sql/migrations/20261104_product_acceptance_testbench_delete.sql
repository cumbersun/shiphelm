BEGIN;

-- Only explicit cleanup of one test-environment console run may remove its
-- records. Formal and manually arranged reviews retain their audit guards.
CREATE OR REPLACE FUNCTION public.product_acceptance_can_delete_test_run(target uuid) RETURNS boolean
LANGUAGE sql STABLE AS $$
 SELECT target::text = current_setting('codrive.acceptance_testbench_delete_run', true)
  AND EXISTS (SELECT 1 FROM public.product_acceptance_runs
   WHERE id=target AND environment='test' AND policy_key LIKE 'testbench-v1/%');
$$;

CREATE OR REPLACE FUNCTION public.product_acceptance_immutable_row() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  IF TG_TABLE_NAME IN ('product_acceptance_management_receipts','product_acceptance_assignment_overrides')
   AND EXISTS (SELECT 1 FROM public.product_acceptance_selections s
    WHERE s.id=(to_jsonb(OLD)->>'selection_id')::uuid AND public.product_acceptance_can_delete_test_run(s.run_id))
  THEN RETURN OLD; END IF;
  IF TG_TABLE_NAME='mission_acceptance_result_history'
   AND EXISTS (SELECT 1 FROM public.product_acceptance_selections s
    WHERE s.mission_id=(to_jsonb(OLD)->>'mission_id')::uuid AND public.product_acceptance_can_delete_test_run(s.run_id))
  THEN RETURN OLD; END IF;
 END IF;
 RAISE EXCEPTION 'product acceptance evidence is immutable: %', TG_TABLE_NAME USING ERRCODE='23514';
END;
$$;

CREATE OR REPLACE FUNCTION public.product_acceptance_guard_claim() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' AND public.product_acceptance_can_delete_test_run(OLD.run_id) THEN RETURN OLD; END IF;
 IF OLD.state='committed' THEN
  IF TG_OP='DELETE' THEN RAISE EXCEPTION 'committed participation cannot be released' USING ERRCODE='23514'; END IF;
  IF NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'committed participation cannot be changed' USING ERRCODE='23514'; END IF;
 END IF;
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION public.product_acceptance_guard_run_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' AND public.product_acceptance_can_delete_test_run(OLD.id) THEN RETURN OLD; END IF;
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'established batch cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.environment IS DISTINCT FROM OLD.environment OR NEW.policy_key IS DISTINCT FROM OLD.policy_key
  OR NEW.week_start IS DISTINCT FROM OLD.week_start OR NEW.initial_week_start IS DISTINCT FROM OLD.initial_week_start
  OR NEW.scheduled_at IS DISTINCT FROM OLD.scheduled_at OR NEW.cutoff_at IS DISTINCT FROM OLD.cutoff_at
  OR NEW.config_snapshot IS DISTINCT FROM OLD.config_snapshot OR NEW.config_fingerprint IS DISTINCT FROM OLD.config_fingerprint
  OR NEW.algorithm_version IS DISTINCT FROM OLD.algorithm_version OR NEW.random_state IS DISTINCT FROM OLD.random_state
  OR (OLD.reviewer_roster IS NOT NULL AND NEW.reviewer_roster IS DISTINCT FROM OLD.reviewer_roster)
 THEN RAISE EXCEPTION 'established batch inputs are immutable' USING ERRCODE='23514'; END IF;
 RETURN NEW;
END;
$$;

CREATE OR REPLACE FUNCTION public.product_acceptance_guard_selection_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' AND public.product_acceptance_can_delete_test_run(OLD.run_id) THEN RETURN OLD; END IF;
 IF TG_OP='DELETE' THEN RAISE EXCEPTION 'formal selection cannot be deleted' USING ERRCODE='23514'; END IF;
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.run_id IS DISTINCT FROM OLD.run_id OR NEW.requirement_id IS DISTINCT FROM OLD.requirement_id
  OR NEW.candidate_revision IS DISTINCT FROM OLD.candidate_revision OR NEW.role IS DISTINCT FROM OLD.role OR NEW.mode IS DISTINCT FROM OLD.mode
  OR NEW.frozen_facts IS DISTINCT FROM OLD.frozen_facts OR NEW.group_counts IS DISTINCT FROM OLD.group_counts
  OR (OLD.mission_id IS NOT NULL AND NEW.mission_id IS DISTINCT FROM OLD.mission_id)
  OR (OLD.reviewer_id IS NOT NULL AND NEW.reviewer_id IS DISTINCT FROM OLD.reviewer_id)
  OR (OLD.assignment_state IS NOT NULL AND NEW.assignment_state IS DISTINCT FROM OLD.assignment_state)
  OR (OLD.assigned_at IS NOT NULL AND NEW.assigned_at IS DISTINCT FROM OLD.assigned_at)
  OR (OLD.assignment_snapshot IS NOT NULL AND NEW.assignment_snapshot IS DISTINCT FROM OLD.assignment_snapshot)
  OR (OLD.reviewer_id IS NOT NULL AND NEW.assignment_reason IS DISTINCT FROM OLD.assignment_reason)
 THEN RAISE EXCEPTION 'formal selection identity and locked assignment are immutable' USING ERRCODE='23514'; END IF;
 IF NEW.effective_reviewer_id IS DISTINCT FROM OLD.effective_reviewer_id OR NEW.override_version IS DISTINCT FROM OLD.override_version THEN
  IF OLD.mission_id IS NOT NULL OR NEW.effective_reviewer_id IS NULL OR NEW.override_version<>OLD.override_version+1
   OR NOT EXISTS(SELECT 1 FROM public.product_acceptance_assignment_overrides o WHERE o.selection_id=OLD.id AND o.version=NEW.override_version AND o.reviewer_id=NEW.effective_reviewer_id)
  THEN RAISE EXCEPTION 'effective reviewer requires an unpublished versioned assignment audit' USING ERRCODE='23514'; END IF;
 END IF;
 RETURN NEW;
END;
$$;

COMMIT;
