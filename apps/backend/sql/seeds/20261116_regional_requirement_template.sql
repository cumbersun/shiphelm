-- Historical installation only. A first production template is created in the template editor.
-- For an installation still publishing the original seeded flow, mark that template on rerun.
DO $$
DECLARE
    regional_template_id uuid;
BEGIN
    IF EXISTS (SELECT 1 FROM requirement_templates WHERE template_key = 'regional_requirement') THEN
        UPDATE requirement_templates t
        SET extra = coalesce(t.extra, '{}'::jsonb) || '{"legacyRegionalFlow":true}'::jsonb
        WHERE t.template_key = 'regional_requirement' AND t.status = 'PUBLISHED' AND t.deleted_at IS NULL
          AND NOT (coalesce(t.extra, '{}'::jsonb) ? 'legacyRegionalFlow')
          AND (EXISTS (SELECT 1 FROM requirements r WHERE r.template_id = t.id AND r.requirement_type = 'REGIONAL')
               OR (t.version IN (1, 2) AND EXISTS (
                   SELECT 1 FROM requirement_template_phases p
                   JOIN requirement_template_nodes n ON n.template_phase_id = p.id AND n.deleted_at IS NULL
                   WHERE p.template_id = t.id AND p.deleted_at IS NULL
                     AND n.node_code IN ('rg_assess', 'rg_local_review', 'rg_followup')
                   GROUP BY p.id HAVING count(DISTINCT n.node_code) = 3
               )));
        RETURN;
    END IF;

    IF (SELECT count(DISTINCT role_key) FROM roles
        WHERE role_key IN ('PMO', 'PD', 'DEV', 'QC') AND deleted_at IS NULL) <> 4 THEN
        RAISE EXCEPTION 'The regional requirement template requires PMO, PD, DEV and QC roles';
    END IF;

    INSERT INTO requirement_templates
        (template_key, name, description, version, status, is_default, selectable, extra)
    VALUES
        ('regional_requirement', '分站需求', '用于分站需求评估、本地审核、执行及验收。', 1, 'PUBLISHED', false, true, '{"legacyRegionalFlow":true}'::jsonb)
    ON CONFLICT (template_key, version) DO NOTHING
    RETURNING id INTO regional_template_id;

    IF regional_template_id IS NULL THEN
        RETURN;
    END IF;

    INSERT INTO requirement_template_phases (template_id, owner_role_id, phase_code, phase_name, phase_order)
    SELECT regional_template_id, r.id, p.code, p.title, p.position
    FROM (VALUES
        ('START', '新建', 1, 'PMO'),
        ('RESEARCH', '分站前置', 2, 'PMO'),
        ('DESIGN', '需求设计', 3, 'PD'),
        ('REVIEW', '需求外审', 4, 'PD'),
        ('SCHEDULING', '评估排期', 5, 'PMO'),
        ('IMPLEMENT', '开发联调', 6, 'DEV'),
        ('TEST', '测试验证', 7, 'QC'),
        ('PRE_RELEASE', '预发验证', 8, 'QC'),
        ('ACCEPTANCE', '本地验收', 9, 'PMO'),
        ('RELEASE', '生产发布', 10, 'DEV')
    ) AS p(code, title, position, role_key)
    JOIN roles r ON r.role_key = p.role_key AND r.deleted_at IS NULL;

    INSERT INTO requirement_template_nodes (
        template_phase_id, role_id, node_code, title, series, node_type, sort_order, can_skip,
        skip_task_generation, status_text, default_task_rules, input_context, output_summary
    )
    SELECT p.id, p.owner_role_id, n.code, n.title, n.series, 'WORKFLOW_CARD', n.position, n.skippable,
           n.code = 'rg_start', n.status_text,
           CASE WHEN n.task IS NOT NULL THEN jsonb_build_array(jsonb_strip_nulls(jsonb_build_object(
               'ruleKey', n.code, 'title', n.task, 'roleId', p.owner_role_id, 'taskKind', n.task_kind,
               'taskSubType', CASE WHEN n.code = 'rg_review' THEN 'review' END
           ))) END, '{}'::jsonb, '{}'::jsonb
    FROM (VALUES
        ('START',       'rg_start',        '新建',     'M', 1, false, '新建',     NULL,           NULL),
        ('RESEARCH',    'rg_assess',       '需求评估', 'M', 1, true,  '需求评估', '分站需求评估', 'operation'),
        ('RESEARCH',    'rg_local_review', '本地审核', 'M', 2, true,  '本地审核', '分站本地审核', 'operation'),
        ('RESEARCH',    'rg_followup',     '进行中',   'M', 3, true,  '进行中',   '执行跟进',     'operation'),
        ('DESIGN',      'rg_design',       '需求设计', 'P', 1, true,  '设计中',   '需求设计',     'delivery'),
        ('REVIEW',      'rg_review',       '需求外审', 'P', 1, true,  '设计中',   '需求外审',     'operation'),
        ('SCHEDULING',  'rg_scheduling',   '评估排期', 'M', 1, true,  '排期中',   NULL,           NULL),
        ('IMPLEMENT',   'rg_develop',      '开发联调', 'V', 1, true,  '开发中',   NULL,           NULL),
        ('TEST',        'rg_test',         '测试验证', 'T', 1, true,  '测试中',   '测试验证',     'delivery'),
        ('PRE_RELEASE', 'rg_pre_release',  '预发验证', 'T', 1, true,  '测试中',   '预发验证',     'delivery'),
        ('ACCEPTANCE',  'rg_accept',       '本地验收', 'M', 1, true,  '本地验收', '分站本地验收', 'operation'),
        ('RELEASE',     'rg_release',      '生产发布', 'V', 1, true,  '发布中',   NULL,           NULL)
    ) AS n(phase, code, title, series, position, skippable, status_text, task, task_kind)
    JOIN requirement_template_phases p ON p.template_id = regional_template_id AND p.phase_code = n.phase;
END $$;
