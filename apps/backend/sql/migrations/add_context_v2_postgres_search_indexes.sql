-- Context V2 ordinary-object body search acceleration.
--
-- This migration adds no business columns and no search sidecar. The indexed
-- expressions intentionally match the PostgreSQL lane's allow-listed body
-- expressions. Keep ContextMCP.PostgresLaneEnabled=false until this migration
-- has been applied and representative queries have been checked with EXPLAIN.

CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE INDEX IF NOT EXISTS idx_projects_context_v2_search_trgm
    ON public.projects USING gin ((
        coalesce(project_key, '') || ' ' || coalesce(project_code, '') || ' ' ||
        coalesce(name, '') || ' ' || coalesce(description, '') || ' ' ||
        coalesce(background, '') || ' ' || coalesce(include_scope, '') || ' ' ||
        coalesce(exclude_scope, '') || ' ' || coalesce(business_goal, '') || ' ' ||
        coalesce(positioning, '') || ' ' || coalesce(benefit_achievement, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_context_v2_search_trgm
    ON public.requirements USING gin ((
        coalesce(requirement_no, '') || ' ' || coalesce(title, '') || ' ' ||
        coalesce(description, '') || ' ' || coalesce(summary, '') || ' ' ||
        coalesce(terminate_reason, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_bugs_context_v2_search_trgm
    ON public.bugs USING gin ((
        coalesce(bug_no, '') || ' ' || coalesce(title, '') || ' ' ||
        coalesce(description, '') || ' ' || coalesce(expected_result, '') || ' ' ||
        coalesce(actual_result, '') || ' ' || coalesce(resolution::text, '') || ' ' ||
        coalesce(note, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_phases_context_v2_search_trgm
    ON public.requirement_phases USING gin ((
        coalesce(phase_code, '') || ' ' || coalesce(phase_name, '') || ' ' ||
        coalesce(summary, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_nodes_context_v2_search_trgm
    ON public.requirement_nodes USING gin ((
        coalesce(node_code, '') || ' ' || coalesce(title, '') || ' ' ||
        coalesce(description, '') || ' ' || coalesce(input_context::text, '') || ' ' ||
        coalesce(output_summary::text, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_work_items_context_v2_search_trgm
    ON public.work_items USING gin ((
        coalesce(title, '') || ' ' ||
        coalesce(nullif(description, ''), extra::jsonb #>> '{agent_fields,description}', '') || ' ' ||
        coalesce(status, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_tasks_context_v2_search_trgm
    ON public.requirement_tasks USING gin ((
        coalesce(task_no, '') || ' ' || coalesce(prompt, '') || ' ' ||
        coalesce(result_summary::text, '') || ' ' || coalesce(generated_material::text, '') || ' ' ||
        coalesce(error_message, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_documents_context_v2_search_trgm
    ON public.documents USING gin ((
        coalesce(doc_key, '') || ' ' || coalesce(title, '') || ' ' ||
        coalesce(summary, '') || ' ' || coalesce(plain_text, '') || ' ' ||
        coalesce(content::text, '')
    ) gin_trgm_ops)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_comments_context_v2_search_trgm
    ON public.requirement_comments USING gin ((coalesce(content, '')) gin_trgm_ops)
    WHERE deleted_at IS NULL;
