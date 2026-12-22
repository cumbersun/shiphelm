-- Remove only the retired Agent Workflow system, separate from current Workflow configuration.
-- One explicit DROP handles the internal definitions/versions foreign-key cycle.
-- Default RESTRICT rejects unexpected external dependencies without deleting them.
BEGIN;

DROP TABLE IF EXISTS
    public.workflow_active_edges,
    public.workflow_agent_messages,
    public.workflow_attempts,
    public.workflow_bind_tokens,
    public.workflow_bindings,
    public.workflow_checks,
    public.workflow_definitions,
    public.workflow_gateway_leases,
    public.workflow_node_runs,
    public.workflow_result_artifacts,
    public.workflow_results,
    public.workflow_run_events,
    public.workflow_runs,
    public.workflow_versions;

COMMIT;
