-- Historical v3 to v4 upgrade only. Apply 20261119_regional_allowed_phase_codes.sql first.
BEGIN;

DO $$
DECLARE
    previous_id uuid;
    new_id uuid;
    front_phase requirement_template_phases%ROWTYPE;
BEGIN
    IF EXISTS (
        SELECT 1 FROM requirement_templates
        WHERE template_key = 'regional_requirement' AND version = 4 AND deleted_at IS NULL
    ) THEN
        RETURN;
    END IF;

    SELECT id INTO previous_id FROM requirement_templates
    WHERE template_key = 'regional_requirement' AND version = 3 AND status = 'PUBLISHED' AND deleted_at IS NULL
    FOR UPDATE;
    IF previous_id IS NULL THEN
        RAISE EXCEPTION 'Expected the published regional v3 template';
    END IF;

    SELECT p.* INTO STRICT front_phase
    FROM requirement_template_phases p
    JOIN requirement_template_nodes n ON n.template_phase_id = p.id AND n.deleted_at IS NULL
    WHERE p.template_id = previous_id AND p.deleted_at IS NULL AND n.node_code = 'rg_assess';
    IF NOT EXISTS (
        SELECT 1 FROM requirement_template_nodes
        WHERE template_phase_id = front_phase.id AND node_code = 'rg_local_review' AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'Expected regional v3 assessment and local review in the same phase';
    END IF;
    IF EXISTS (
        SELECT 1 FROM requirement_template_nodes
        WHERE template_phase_id = front_phase.id AND deleted_at IS NULL
              AND node_code NOT IN ('rg_assess', 'rg_local_review', 'rg_followup')
    ) THEN
        RAISE EXCEPTION 'Unexpected regional v3 front phase card; refusing to drop it';
    END IF;

    UPDATE requirement_templates SET status = 'ARCHIVED', selectable = false, updated_at = now()
    WHERE id = previous_id;

    INSERT INTO requirement_templates (id, template_key, name, description, version, status, is_default, selectable, extra)
    SELECT gen_random_uuid(), template_key, name, description, 4, 'PUBLISHED', false, true,
           jsonb_set(coalesce(extra, '{}'::jsonb), '{developmentFlow}',
                     '{"enabled":true,"phaseCodes":["ASSESSMENT","LOCAL_REVIEW","RESEARCH","REVIEW","SCHEDULING","IMPLEMENT","TEST","PRE_RELEASE","RELEASE"]}'::jsonb)
    FROM requirement_templates WHERE id = previous_id
    RETURNING id INTO new_id;

    INSERT INTO requirement_template_phases (id, template_id, phase_code, phase_name, phase_order, owner_role_id, extra)
    SELECT gen_random_uuid(), new_id, phase_code, phase_name,
           phase_order + CASE WHEN phase_order > front_phase.phase_order THEN 1 ELSE 0 END,
           owner_role_id, extra
    FROM requirement_template_phases WHERE template_id = previous_id AND deleted_at IS NULL AND id <> front_phase.id
    UNION ALL
    SELECT gen_random_uuid(), new_id, phase.code, phase.name, front_phase.phase_order + phase.position,
           front_phase.owner_role_id, front_phase.extra
    FROM (VALUES ('ASSESSMENT', '需求评估', 0), ('LOCAL_REVIEW', '本地审核', 1)) phase(code, name, position);

    INSERT INTO requirement_template_nodes (
        id, template_phase_id, role_id, category, node_code, title, description, series, node_type, sort_order,
        can_skip, skip_task_generation, prompt_template, input_context, output_summary, status_text, extra, default_task_rules
    )
    SELECT gen_random_uuid(), target.id, src.role_id, src.category, src.node_code, src.title, src.description,
           src.series, src.node_type, CASE WHEN p.id = front_phase.id THEN 1 ELSE src.sort_order END,
           src.can_skip, src.skip_task_generation, src.prompt_template,
           src.input_context, src.output_summary, src.status_text, src.extra, src.default_task_rules
    FROM requirement_template_nodes src
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = previous_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = CASE
        WHEN src.node_code = 'rg_assess' THEN 'ASSESSMENT'
        WHEN src.node_code = 'rg_local_review' THEN 'LOCAL_REVIEW'
        ELSE p.phase_code
    END
    WHERE src.deleted_at IS NULL AND src.node_code <> 'rg_followup';

    INSERT INTO requirement_template_node_skills (id, template_node_id, skill_id, sort_order, is_default)
    SELECT gen_random_uuid(), dest.id, s.skill_id, s.sort_order, s.is_default
    FROM requirement_template_node_skills s
    JOIN requirement_template_nodes src ON src.id = s.template_node_id AND src.deleted_at IS NULL
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = previous_id AND p.deleted_at IS NULL
    JOIN requirement_template_nodes dest ON dest.node_code = src.node_code
    JOIN requirement_template_phases target ON target.id = dest.template_phase_id AND target.template_id = new_id
    WHERE s.deleted_at IS NULL;

    INSERT INTO workflow_node_bindings (workflow_id, template_id, template_name, node_id, node_name, is_default)
    SELECT b.workflow_id, new_id, t.name, dest.id, dest.title, b.is_default
    FROM workflow_node_bindings b
    JOIN requirement_template_nodes src ON src.id = b.node_id AND src.deleted_at IS NULL
    JOIN requirement_template_nodes dest ON dest.node_code = src.node_code
    JOIN requirement_template_phases target ON target.id = dest.template_phase_id AND target.template_id = new_id
    JOIN requirement_templates t ON t.id = new_id
    WHERE b.template_id = previous_id;
END $$;

COMMIT;
