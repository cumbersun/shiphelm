-- Align the built-in V004 default product requirement template (prd-rnd v1)
-- with Backend requirement creation and information review anchoring:
-- ensure its START phase has the pre-completed start_1 node while preserving
-- P1/P2/P3, user-customized templates, and already-instantiated requirements.
DO $migration$
DECLARE
    target_template_id CONSTANT uuid := '70000000-0000-0000-0000-000000000001'::uuid;
    target_phase_id    CONSTANT uuid := '71000000-0000-0000-0000-000000000001'::uuid;
    target_node_id     CONSTANT uuid := '72000000-0000-0000-0000-000000000000'::uuid;
    pd_role_id         uuid;
    shift_offset       integer;
BEGIN
    -- Strictly scope to the built-in V004 default prd-rnd v1 template and its
    -- seeded START phase; never mutate user-created or custom default templates.
    IF NOT EXISTS (
        SELECT 1
        FROM public.requirement_templates t
        JOIN public.requirement_template_phases p
          ON p.template_id = t.id
        WHERE t.id = target_template_id
          AND t.template_key = 'prd-rnd'
          AND t.version = 1
          AND t.status = 'PUBLISHED'
          AND t.is_default = true
          AND t.deleted_at IS NULL
          AND COALESCE(t.extra ->> 'seed', '') IN ('V004', 'V005')
          AND p.id = target_phase_id
          AND p.phase_code = 'START'
          AND p.deleted_at IS NULL
          AND COALESCE(p.extra ->> 'seed', '') IN ('V004', 'V005')
    ) THEN
        RETURN;
    END IF;

    -- Keep any existing start_1 node (active or historical) untouched and avoid duplicates.
    IF EXISTS (
        SELECT 1
        FROM public.requirement_template_nodes n
        JOIN public.requirement_template_phases p
          ON p.id = n.template_phase_id
        WHERE p.template_id = target_template_id
          AND n.node_code = 'start_1'
    ) OR EXISTS (
        SELECT 1
        FROM public.requirement_template_nodes
        WHERE id = target_node_id
    ) THEN
        RETURN;
    END IF;

    SELECT r.id
    INTO pd_role_id
    FROM public.roles r
    WHERE r.role_key = 'PD'
      AND r.deleted_at IS NULL
    LIMIT 1;

    IF pd_role_id IS NULL THEN
        RAISE EXCEPTION 'Migration 022 requires active PD role for built-in default product template start_1 node';
    END IF;

    -- Two-step positive sort_order shift avoids colliding with uk_requirement_template_nodes_sort
    -- while keeping all existing START phase nodes (e.g. P1/P2/P3) in order after start_1.
    SELECT COALESCE(MAX(sort_order), 0) + 1000
    INTO shift_offset
    FROM public.requirement_template_nodes
    WHERE template_phase_id = target_phase_id;

    UPDATE public.requirement_template_nodes
    SET sort_order = sort_order + shift_offset
    WHERE template_phase_id = target_phase_id
      AND sort_order >= 1;

    UPDATE public.requirement_template_nodes
    SET sort_order = sort_order - shift_offset + 1,
        updated_at = now()
    WHERE template_phase_id = target_phase_id
      AND sort_order > shift_offset;

    INSERT INTO public.requirement_template_nodes (
        id,
        template_phase_id,
        role_id,
        category,
        node_code,
        title,
        description,
        series,
        node_type,
        sort_order,
        can_skip,
        skip_task_generation,
        prompt_template,
        input_context,
        output_summary,
        status_text,
        extra
    ) VALUES (
        target_node_id,
        target_phase_id,
        pd_role_id,
        'PD',
        'start_1',
        '新建',
        '需求新建与信息审查起点',
        'P',
        'WORKFLOW_CARD',
        1,
        false,
        true,
        NULL,
        '{}'::jsonb,
        '{}'::jsonb,
        '新建',
        '{"seed":"022_default_product_template_start_node","templateType":"prd-rnd"}'::jsonb
    );
END
$migration$;
