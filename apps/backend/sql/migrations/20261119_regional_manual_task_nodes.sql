BEGIN;

-- Remove the shipped default rules while keeping these nodes open for manual work items.
UPDATE requirement_template_nodes n
SET default_task_rules = (
    SELECT jsonb_agg(rule ORDER BY position)
    FROM jsonb_array_elements(n.default_task_rules) WITH ORDINALITY AS rules(rule, position)
    WHERE rule->>'ruleKey' IS DISTINCT FROM n.node_code
)
FROM requirement_template_phases p, requirement_templates t
WHERE n.template_phase_id = p.id AND p.template_id = t.id
  AND t.template_key = 'regional_requirement'
  AND n.node_code IN ('rg_scheduling', 'rg_develop', 'rg_release')
  AND n.default_task_rules @> jsonb_build_array(jsonb_build_object('ruleKey', n.node_code));

UPDATE requirement_nodes n
SET default_task_rules = (
    SELECT jsonb_agg(rule ORDER BY position)
    FROM jsonb_array_elements(n.default_task_rules) WITH ORDINALITY AS rules(rule, position)
    WHERE rule->>'ruleKey' IS DISTINCT FROM n.node_code
)
FROM requirements r
WHERE n.requirement_id = r.id AND r.requirement_type = 'REGIONAL'
  AND n.node_code IN ('rg_scheduling', 'rg_develop', 'rg_release')
  AND n.deleted_at IS NULL AND r.deleted_at IS NULL
  AND n.default_task_rules @> jsonb_build_array(jsonb_build_object('ruleKey', n.node_code));

-- Retain assigned, started, edited and manually created tasks.
UPDATE work_items w
SET deleted_at = NOW(), updated_at = NOW()
FROM requirement_nodes n, requirements r
WHERE w.requirement_node_id::text = n.id::text AND n.requirement_id = r.id
  AND r.requirement_type = 'REGIONAL'
  AND n.node_code IN ('rg_scheduling', 'rg_develop', 'rg_release')
  AND n.deleted_at IS NULL AND r.deleted_at IS NULL AND w.deleted_at IS NULL
  AND w.work_item_type = 'requirement' AND w.source_task_rule_key = n.node_code AND w.title = n.title
  AND w.status = 'pending' AND w.assignee_user_id IS NULL AND w.updated_at = w.created_at
  AND w.started_at IS NULL AND w.completed_at IS NULL
  AND w.planned_start_at IS NULL AND w.planned_end_at IS NULL AND w.estimate_days IS NULL;

COMMIT;
