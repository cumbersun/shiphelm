-- ---------------------------------------------------------------------------
-- V005: repair / seed requirement templates after V004 has already run
--
-- 目标：
-- 1. 将原默认模板修正为“产研需求”（5 阶段、全部卡片）
-- 2. 新增“快速需求”模板（3 阶段）
-- 3. 保证脚本可重复执行
-- ---------------------------------------------------------------------------

-- 确保只有“产研需求”是默认模板
update requirement_templates
set is_default = false,
    updated_at = now()
where deleted_at is null;

-- ---------------------------------------------------------------------------
-- 1. 产研需求模板（修正 V004 原默认模板）
-- ---------------------------------------------------------------------------
insert into requirement_templates (
    id, template_key, name, description, version, status, is_default,
    created_at, updated_at, extra
) values (
    '70000000-0000-0000-0000-000000000001',
    'prd-rnd',
    '产研需求',
    '标准产研需求模板，包含 5 个阶段与全部卡片。',
    1,
    'PUBLISHED',
    true,
    now(),
    now(),
    '{"seed":"V005","templateType":"prd-rnd","source":"full-lifecycle-template"}'::jsonb
)
on conflict (id) do update
set template_key = excluded.template_key,
    name = excluded.name,
    description = excluded.description,
    version = excluded.version,
    status = excluded.status,
    is_default = excluded.is_default,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_id,
       r.id,
       seeded.phase_code,
       seeded.phase_name,
       seeded.phase_order,
       now(),
       now(),
       seeded.extra
from (
    values
        ('71000000-0000-0000-0000-000000000001'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PD',  'START',     '阶段一：需求启动', 1, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('71000000-0000-0000-0000-000000000002'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PD',  'RESEARCH',  '阶段二：需求预研', 2, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('71000000-0000-0000-0000-000000000003'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PM',  'DESIGN',    '阶段三：深化设计', 3, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('71000000-0000-0000-0000-000000000004'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'DEV', 'IMPLEMENT', '阶段四：需求实施', 4, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('71000000-0000-0000-0000-000000000005'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'QC',  'RELEASE',   '阶段五：需求发布', 5, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb)
) seeded(id, template_id, owner_role_key, phase_code, phase_name, phase_order, extra)
join roles r on r.role_key = seeded.owner_role_key
on conflict (id) do update
set template_id = excluded.template_id,
    owner_role_id = excluded.owner_role_id,
    phase_code = excluded.phase_code,
    phase_name = excluded.phase_name,
    phase_order = excluded.phase_order,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_nodes (
    id, template_phase_id, role_id, node_code, title, series, node_type,
    sort_order, can_skip, prompt_template, input_context, output_summary,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_phase_id,
       r.id,
       seeded.node_code,
       seeded.title,
       seeded.series,
       seeded.node_type,
       seeded.sort_order,
       seeded.can_skip,
       seeded.prompt_template,
       seeded.input_context,
       seeded.output_summary,
       now(),
       now(),
       seeded.extra
from (
    values
        ('72000000-0000-0000-0000-000000000001'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P1', '需求调研',         'P', 'WORKFLOW_CARD', 1, true,  '请完成需求调研', '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000002'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P2', '竞品分析',         'P', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000003'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P3', '需求文档生成',     'P', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000004'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'PD',  'P5', 'PRD 持续精化',     'P', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000005'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'UI',  'D1', 'UI 框架预研',      'D', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000006'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'DEV', 'V1', '技术架构预研',     'V', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000007'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'QC',  'T1', '测试策略预研',     'T', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000008'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'PM',  'M1', '需求排期',         'M', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000009'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'UI',  'D2', '高保真 UI 设计',   'D', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000010'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'DEV', 'V2', '技术方案确认',     'V', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000011'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'QC',  'T2', '测试用例详化',     'T', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000012'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'DEV', 'V3', '代码实现与审查',   'V', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000013'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'QC',  'T3', '逐模块测试',       'T', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000014'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'PD',  'P7', 'PD 验收',         'P', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000015'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'UI',  'D3', 'UI 验收',         'D', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000016'::uuid, '71000000-0000-0000-0000-000000000005'::uuid, 'QC',  'T4', '最终回归测试',     'T', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('72000000-0000-0000-0000-000000000017'::uuid, '71000000-0000-0000-0000-000000000005'::uuid, 'DEV', 'V4', '安全合规扫描',     'V', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb)
) seeded(id, template_phase_id, role_key, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra)
join roles r on r.role_key = seeded.role_key
on conflict (id) do update
set template_phase_id = excluded.template_phase_id,
    role_id = excluded.role_id,
    node_code = excluded.node_code,
    title = excluded.title,
    series = excluded.series,
    node_type = excluded.node_type,
    sort_order = excluded.sort_order,
    can_skip = excluded.can_skip,
    prompt_template = excluded.prompt_template,
    input_context = excluded.input_context,
    output_summary = excluded.output_summary,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_node_skills (
    id, template_node_id, skill_id, sort_order, is_default,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_node_id,
       s.id,
       seeded.sort_order,
       seeded.is_default,
       now(),
       now(),
       seeded.extra
from (
    values
        ('73000000-0000-0000-0000-000000000001'::uuid, '72000000-0000-0000-0000-000000000002'::uuid, 'competitive-research',                   1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000002'::uuid, '72000000-0000-0000-0000-000000000003'::uuid, 'ai-capability-spec',                    1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000003'::uuid, '72000000-0000-0000-0000-000000000004'::uuid, 'figma-make-design-spec',                1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000004'::uuid, '72000000-0000-0000-0000-000000000004'::uuid, 'test-cases',                            2, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000005'::uuid, '72000000-0000-0000-0000-000000000006'::uuid, 'trace',                                 1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000006'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'ai-test-orchestrator',                  1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000007'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'requirement-analyzer',                  2, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000008'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-design',                      3, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000009'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-writer',                      4, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000010'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-generation',                  5, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000011'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'incremental-coverage-test-generator',   6, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000012'::uuid, '72000000-0000-0000-0000-000000000010'::uuid, 'technical-doc',                         1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000013'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'audit',                                 1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000014'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'coder',                                 2, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000015'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'guard',                                 3, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000016'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'qa',                                    4, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000017'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'ship',                                  5, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000018'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'ai-test-orchestrator',                  1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000019'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'requirement-analyzer',                  2, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000020'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'test-point-analyzer',                   3, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000021'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'test-report-analyzer',                  4, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000022'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'locust-load-tester',                    5, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000023'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'lark-report-publisher',                 6, false, '{"seed":"V005","templateType":"prd-rnd"}'::jsonb),
        ('73000000-0000-0000-0000-000000000024'::uuid, '72000000-0000-0000-0000-000000000017'::uuid, 'security-compliance-review',            1, true,  '{"seed":"V005","templateType":"prd-rnd"}'::jsonb)
) seeded(id, template_node_id, skill_key, sort_order, is_default, extra)
join skills s on s.skill_key = seeded.skill_key
on conflict (id) do update
set template_node_id = excluded.template_node_id,
    skill_id = excluded.skill_id,
    sort_order = excluded.sort_order,
    is_default = excluded.is_default,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

-- ---------------------------------------------------------------------------
-- 2. 快速需求模板（3 阶段）
-- ---------------------------------------------------------------------------
insert into requirement_templates (
    id, template_key, name, description, version, status, is_default,
    created_at, updated_at, extra
) values (
    '70000000-0000-0000-0000-000000000002',
    'quick-demand',
    '快速需求',
    '快速需求模板，覆盖需求启动、需求实施、需求发布三个阶段。',
    1,
    'PUBLISHED',
    false,
    now(),
    now(),
    '{"seed":"V005","templateType":"quick-demand"}'::jsonb
)
on conflict (id) do update
set template_key = excluded.template_key,
    name = excluded.name,
    description = excluded.description,
    version = excluded.version,
    status = excluded.status,
    is_default = excluded.is_default,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_id,
       r.id,
       seeded.phase_code,
       seeded.phase_name,
       seeded.phase_order,
       now(),
       now(),
       seeded.extra
from (
    values
        ('71000000-0000-0000-0000-000000000101'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'PD',  'START',     '阶段一：需求启动', 1, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('71000000-0000-0000-0000-000000000102'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'DEV', 'IMPLEMENT', '阶段二：需求实施', 2, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('71000000-0000-0000-0000-000000000103'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'QC',  'RELEASE',   '阶段三：需求发布', 3, '{"seed":"V005","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_id, owner_role_key, phase_code, phase_name, phase_order, extra)
join roles r on r.role_key = seeded.owner_role_key
on conflict (id) do update
set template_id = excluded.template_id,
    owner_role_id = excluded.owner_role_id,
    phase_code = excluded.phase_code,
    phase_name = excluded.phase_name,
    phase_order = excluded.phase_order,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_nodes (
    id, template_phase_id, role_id, node_code, title, series, node_type,
    sort_order, can_skip, prompt_template, input_context, output_summary,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_phase_id,
       r.id,
       seeded.node_code,
       seeded.title,
       seeded.series,
       seeded.node_type,
       seeded.sort_order,
       seeded.can_skip,
       seeded.prompt_template,
       seeded.input_context,
       seeded.output_summary,
       now(),
       now(),
       seeded.extra
from (
    values
        ('72000000-0000-0000-0000-000000000101'::uuid, '71000000-0000-0000-0000-000000000101'::uuid, 'PD',  'P3', '需求文档生成',   'P', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000102'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'DEV', 'V1', '技术架构预研',   'V', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000103'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'QC',  'T1', '测试策略预研',   'T', 'WORKFLOW_CARD', 2, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000104'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'DEV', 'V3', '代码实现与审查', 'V', 'WORKFLOW_CARD', 3, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000105'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'QC',  'T3', '逐模块测试',     'T', 'WORKFLOW_CARD', 4, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000106'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'PD',  'P7', 'PD 验收',       'P', 'WORKFLOW_CARD', 5, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000107'::uuid, '71000000-0000-0000-0000-000000000103'::uuid, 'QC',  'T4', '最终回归测试',   'T', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000108'::uuid, '71000000-0000-0000-0000-000000000103'::uuid, 'DEV', 'V4', '安全合规扫描',   'V', 'WORKFLOW_CARD', 2, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V005","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_phase_id, role_key, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra)
join roles r on r.role_key = seeded.role_key
on conflict (id) do update
set template_phase_id = excluded.template_phase_id,
    role_id = excluded.role_id,
    node_code = excluded.node_code,
    title = excluded.title,
    series = excluded.series,
    node_type = excluded.node_type,
    sort_order = excluded.sort_order,
    can_skip = excluded.can_skip,
    prompt_template = excluded.prompt_template,
    input_context = excluded.input_context,
    output_summary = excluded.output_summary,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;

insert into requirement_template_node_skills (
    id, template_node_id, skill_id, sort_order, is_default,
    created_at, updated_at, extra
)
select seeded.id,
       seeded.template_node_id,
       s.id,
       seeded.sort_order,
       seeded.is_default,
       now(),
       now(),
       seeded.extra
from (
    values
        ('73000000-0000-0000-0000-000000000101'::uuid, '72000000-0000-0000-0000-000000000101'::uuid, 'ai-capability-spec',                  1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000102'::uuid, '72000000-0000-0000-0000-000000000102'::uuid, 'trace',                               1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000103'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'ai-test-orchestrator',                1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000104'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'requirement-analyzer',                2, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000105'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-design',                    3, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000106'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-writer',                    4, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000107'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-generation',                5, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000108'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'incremental-coverage-test-generator', 6, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000109'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'audit',                               1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000110'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'coder',                               2, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000111'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'guard',                               3, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000112'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'qa',                                  4, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000113'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'ship',                                5, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000114'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'ai-test-orchestrator',                1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000115'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'requirement-analyzer',                2, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000116'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'test-point-analyzer',                 3, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000117'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'test-report-analyzer',                4, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000118'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'locust-load-tester',                  5, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000119'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'lark-report-publisher',               6, false, '{"seed":"V005","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000120'::uuid, '72000000-0000-0000-0000-000000000108'::uuid, 'security-compliance-review',          1, true,  '{"seed":"V005","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_node_id, skill_key, sort_order, is_default, extra)
join skills s on s.skill_key = seeded.skill_key
on conflict (id) do update
set template_node_id = excluded.template_node_id,
    skill_id = excluded.skill_id,
    sort_order = excluded.sort_order,
    is_default = excluded.is_default,
    updated_at = now(),
    deleted_at = null,
    extra = excluded.extra;
