-- Minimal index set for the hottest Agent MCP read paths observed in prod.
--
-- Prioritize only the predicates already exercised by the optimizations landed
-- in this change set:
-- - codrive.requirement.list
-- - codrive.bug.search
-- - codrive.action.result / requirement.context recent_changes

CREATE INDEX IF NOT EXISTS idx_requirements_updated_active
ON requirements(updated_at DESC)
WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_project_updated_active
ON requirements(project_id, updated_at DESC)
WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_bugs_requirement_status_updated_active
ON bugs(requirement_id, status, updated_at DESC)
WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_bugs_project_status_updated_active
ON bugs(project_id, status, updated_at DESC)
WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_audit_logs_action_id_expr
ON audit_logs ((context ->> 'actionId'));

CREATE INDEX IF NOT EXISTS idx_audit_logs_requirement_id_created_expr
ON audit_logs (((context ->> 'requirementId')), created_at DESC);
