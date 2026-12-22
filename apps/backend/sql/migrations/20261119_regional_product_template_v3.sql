BEGIN;

DO $$
DECLARE
    previous_id uuid;
    new_id uuid;
BEGIN
    IF EXISTS (
        SELECT 1 FROM requirement_templates
        WHERE template_key = 'regional_requirement' AND version = 3 AND deleted_at IS NULL
    ) THEN
        RETURN;
    END IF;

    SELECT id INTO previous_id FROM requirement_templates
    WHERE template_key = 'regional_requirement' AND version = 2 AND status = 'PUBLISHED' AND deleted_at IS NULL
    FOR UPDATE;
    IF previous_id IS NULL THEN
        RAISE EXCEPTION 'Expected the published regional v2 template';
    END IF;

    UPDATE requirement_templates SET status = 'ARCHIVED', selectable = false, updated_at = now()
    WHERE id = previous_id;

    INSERT INTO requirement_templates (id, template_key, name, description, version, status, is_default, selectable)
    SELECT gen_random_uuid(), template_key, name, description, 3, 'PUBLISHED', false, true
    FROM requirement_templates WHERE id = previous_id
    RETURNING id INTO new_id;

    INSERT INTO requirement_template_phases (id, template_id, phase_code, phase_name, phase_order, owner_role_id, extra)
    SELECT gen_random_uuid(), new_id, phase_code, phase_name, phase_order, owner_role_id, extra
    FROM requirement_template_phases WHERE template_id = previous_id AND deleted_at IS NULL;

    INSERT INTO requirement_template_nodes (
        id, template_phase_id, role_id, category, node_code, title, description, series, node_type, sort_order,
        can_skip, skip_task_generation, prompt_template, input_context, output_summary, status_text, extra, default_task_rules
    )
    SELECT gen_random_uuid(), target.id, src.role_id, src.category, src.node_code, src.title, src.description,
           src.series, src.node_type, src.sort_order, src.can_skip, src.skip_task_generation, src.prompt_template,
           src.input_context, src.output_summary, src.status_text, src.extra, src.default_task_rules
    FROM requirement_template_nodes src
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = previous_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    WHERE src.deleted_at IS NULL;

    INSERT INTO requirement_template_node_skills (id, template_node_id, skill_id, sort_order, is_default)
    SELECT gen_random_uuid(), dest.id, s.skill_id, s.sort_order, s.is_default
    FROM requirement_template_node_skills s
    JOIN requirement_template_nodes src ON src.id = s.template_node_id AND src.deleted_at IS NULL
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = previous_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    JOIN requirement_template_nodes dest ON dest.template_phase_id = target.id AND dest.node_code = src.node_code
    WHERE s.deleted_at IS NULL;

    INSERT INTO workflow_node_bindings (workflow_id, template_id, template_name, node_id, node_name, is_default)
    SELECT b.workflow_id, new_id, t.name, dest.id, dest.title, b.is_default
    FROM workflow_node_bindings b
    JOIN requirement_template_nodes src ON src.id = b.node_id AND src.deleted_at IS NULL
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = previous_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    JOIN requirement_template_nodes dest ON dest.template_phase_id = target.id AND dest.node_code = src.node_code
    JOIN requirement_templates t ON t.id = new_id
    WHERE b.template_id = previous_id;
END $$;

COMMIT;
