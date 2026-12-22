BEGIN;

DO $$
DECLARE
    product_id uuid;
    regional_id uuid;
    new_id uuid;
    pd_id uuid;
    start_order integer;
    release_order integer;
BEGIN
    IF EXISTS (SELECT 1 FROM requirement_templates WHERE template_key = 'regional_requirement' AND version = 2) THEN
        RETURN;
    END IF;

    SELECT id INTO product_id FROM requirement_templates
    WHERE template_key = 'new_prd' AND status = 'PUBLISHED' AND is_default AND deleted_at IS NULL;
    SELECT id INTO regional_id FROM requirement_templates
    WHERE template_key = 'regional_requirement' AND version = 1 AND status = 'PUBLISHED' AND deleted_at IS NULL;
    SELECT id INTO pd_id FROM roles WHERE role_key = 'PD' AND deleted_at IS NULL;
    SELECT phase_order INTO start_order FROM requirement_template_phases
    WHERE template_id = product_id AND phase_code = 'START' AND deleted_at IS NULL;
    SELECT phase_order INTO release_order FROM requirement_template_phases
    WHERE template_id = product_id AND phase_code = 'RELEASE' AND deleted_at IS NULL;
    IF product_id IS NULL OR regional_id IS NULL OR pd_id IS NULL OR start_order IS NULL OR release_order IS NULL THEN
        RAISE EXCEPTION 'Expected the published new_prd and regional v1 templates, START/RELEASE phases, and PD role';
    END IF;
    IF EXISTS (SELECT 1 FROM requirement_template_phases WHERE template_id = product_id
               AND phase_code IN ('DESIGN', 'ACCEPTANCE') AND deleted_at IS NULL) THEN
        RAISE EXCEPTION 'The product template already occupies a phase reserved for regional nodes';
    END IF;

    -- Only one version per key may be published. Existing requirements keep their pinned template ID.
    UPDATE requirement_templates
    SET status = 'ARCHIVED', selectable = false, updated_at = now()
    WHERE id = regional_id;

    INSERT INTO requirement_templates (id, template_key, name, description, version, status, is_default, selectable, extra)
    SELECT gen_random_uuid(), template_key, name, description, 2, 'PUBLISHED', false, true, '{"legacyRegionalFlow":true}'::jsonb
    FROM requirement_templates WHERE id = regional_id
    RETURNING id INTO new_id;

    INSERT INTO requirement_template_phases (id, template_id, phase_code, phase_name, phase_order, owner_role_id, extra)
    SELECT gen_random_uuid(), new_id, code, name, row_number() OVER (ORDER BY position), owner_role_id, extra
    FROM (
        SELECT phase_code AS code, phase_name AS name, phase_order * 2 AS position, owner_role_id, extra
        FROM requirement_template_phases WHERE template_id = product_id AND deleted_at IS NULL
        UNION ALL SELECT 'DESIGN', '分站前置', start_order * 2 + 1, pd_id, '{}'::jsonb
        UNION ALL SELECT 'ACCEPTANCE', '本地验收', release_order * 2 - 1, pd_id, '{}'::jsonb
    ) phases;

    INSERT INTO requirement_template_nodes (
        id, template_phase_id, role_id, category, node_code, title, description, series, node_type, sort_order,
        can_skip, skip_task_generation, prompt_template, input_context, output_summary, status_text, extra, default_task_rules
    )
    SELECT gen_random_uuid(), target.id, src.role_id, src.category, src.node_code, src.title, src.description,
           src.series, src.node_type, src.sort_order, src.can_skip, src.skip_task_generation, src.prompt_template,
           src.input_context, src.output_summary, src.status_text, src.extra, src.default_task_rules
    FROM requirement_template_nodes src
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = product_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    WHERE src.deleted_at IS NULL;

    INSERT INTO requirement_template_nodes (
        id, template_phase_id, role_id, category, node_code, title, series, node_type, sort_order, can_skip,
        skip_task_generation, input_context, output_summary, status_text, extra, default_task_rules
    )
    SELECT gen_random_uuid(), phase.id, pd_id, 'PD', node.code, node.title, 'M', 'WORKFLOW_CARD', node.position,
           true, false, '{}'::jsonb, '{}'::jsonb, node.title, '{}'::jsonb,
           jsonb_build_array(jsonb_build_object('ruleKey',node.code,'title',node.task,'roleId',pd_id,
                                              'taskKind','operation','taskSubType','default'))
    FROM (VALUES
        ('DESIGN', 'rg_assess', '需求评估', 1, '分站需求评估'),
        ('DESIGN', 'rg_local_review', '本地审核', 2, '分站本地审核'),
        ('DESIGN', 'rg_followup', '进行中', 3, '执行跟进'),
        ('ACCEPTANCE', 'rg_accept', '本地验收', 1, '分站本地验收')
    ) node(phase_code, code, title, position, task)
    JOIN requirement_template_phases phase ON phase.template_id = new_id AND phase.phase_code = node.phase_code;

    INSERT INTO requirement_template_node_skills (id, template_node_id, skill_id, sort_order, is_default)
    SELECT gen_random_uuid(), dest.id, s.skill_id, s.sort_order, s.is_default
    FROM requirement_template_node_skills s
    JOIN requirement_template_nodes src ON src.id = s.template_node_id AND src.deleted_at IS NULL
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = product_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    JOIN requirement_template_nodes dest ON dest.template_phase_id = target.id AND dest.node_code = src.node_code
    WHERE s.deleted_at IS NULL;

    INSERT INTO workflow_node_bindings (workflow_id, template_id, template_name, node_id, node_name, is_default)
    SELECT b.workflow_id, new_id, t.name, dest.id, dest.title, b.is_default
    FROM workflow_node_bindings b
    JOIN requirement_template_nodes src ON src.id = b.node_id AND src.deleted_at IS NULL
    JOIN requirement_template_phases p ON p.id = src.template_phase_id AND p.template_id = product_id AND p.deleted_at IS NULL
    JOIN requirement_template_phases target ON target.template_id = new_id AND target.phase_code = p.phase_code
    JOIN requirement_template_nodes dest ON dest.template_phase_id = target.id AND dest.node_code = src.node_code
    JOIN requirement_templates t ON t.id = new_id
    WHERE b.template_id = product_id;

END $$;

COMMIT;
