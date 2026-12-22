-- ---------------------------------------------------------------------------
-- Requirement templates (V1)
--
-- 设计目标：
-- 1. 模板表承载“需求创建时的阶段 / 卡片 / 默认 skill 绑定”配置。
-- 2. 当前版本仍沿用现有固定五阶段 phase_code，降低对现有业务逻辑的侵入。
-- 3. 一条 requirement_templates 记录即一个模板版本；requirements 绑定 template_id。
-- ---------------------------------------------------------------------------

-- ---------------------------------------------------------------------------
-- 0. ensure lifecycle roles
-- ---------------------------------------------------------------------------
insert into roles (role_key, name, description, status, sort_order)
values
    ('DEV', 'DEV', '开发', 'ACTIVE', 6)
on conflict (role_key) do nothing;

-- ---------------------------------------------------------------------------
-- 1. requirement_templates
-- ---------------------------------------------------------------------------
create table requirement_templates (
    id                        uuid            primary key default gen_random_uuid(),
    template_key              varchar(64)     not null,
    name                      varchar(128)    not null,
    description               text,
    version                   integer         not null default 1
                              check (version > 0),
    status                    varchar(16)     not null
                              check (status in ('DRAFT', 'PUBLISHED', 'ARCHIVED')),
    is_default                boolean         not null default false,
    created_at                timestamptz     not null default now(),
    updated_at                timestamptz     not null default now(),
    created_by                uuid            references users (id),
    updated_by                uuid            references users (id),
    deleted_at                timestamptz,
    extra                     jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_templates_key_version unique (template_key, version)
);

create index idx_requirement_templates_status on requirement_templates (status);
create index idx_requirement_templates_is_default on requirement_templates (is_default);

create unique index uk_requirement_templates_default_published
    on requirement_templates (is_default)
    where is_default = true and status = 'PUBLISHED' and deleted_at is null;

create unique index uk_requirement_templates_key_published
    on requirement_templates (template_key)
    where status = 'PUBLISHED' and deleted_at is null;

-- ---------------------------------------------------------------------------
-- 2. requirement_template_phases
-- ---------------------------------------------------------------------------
create table requirement_template_phases (
    id                        uuid            primary key default gen_random_uuid(),
    template_id               uuid            not null references requirement_templates (id),
    owner_role_id             uuid            references roles (id),
    phase_code                varchar(32)     not null
                              check (phase_code in ('START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'RELEASE')),
    phase_name                varchar(64)     not null,
    phase_order               smallint        not null
                              check (phase_order between 1 and 5),
    created_at                timestamptz     not null default now(),
    updated_at                timestamptz     not null default now(),
    created_by                uuid            references users (id),
    updated_by                uuid            references users (id),
    deleted_at                timestamptz,
    extra                     jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_template_phases_code unique (template_id, phase_code),
    constraint uk_requirement_template_phases_order unique (template_id, phase_order)
);

create index idx_requirement_template_phases_template_id on requirement_template_phases (template_id);
create index idx_requirement_template_phases_owner_role_id on requirement_template_phases (owner_role_id);

-- ---------------------------------------------------------------------------
-- 3. requirement_template_nodes
-- ---------------------------------------------------------------------------
create table requirement_template_nodes (
    id                        uuid            primary key default gen_random_uuid(),
    template_phase_id         uuid            not null references requirement_template_phases (id),
    role_id                   uuid            not null references roles (id),
    node_code                 varchar(16)     not null,
    title                     varchar(128)    not null,
    series                    varchar(16)     not null
                              check (series in ('P', 'D', 'V', 'T', 'M')),
    node_type                 varchar(32)     not null default 'WORKFLOW_CARD',
    sort_order                integer         not null,
    can_skip                  boolean         not null default true,
    prompt_template           text,
    input_context             jsonb           not null default '{}'::jsonb,
    output_summary            jsonb           not null default '{}'::jsonb,
    created_at                timestamptz     not null default now(),
    updated_at                timestamptz     not null default now(),
    created_by                uuid            references users (id),
    updated_by                uuid            references users (id),
    deleted_at                timestamptz,
    extra                     jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_template_nodes_code unique (template_phase_id, node_code),
    constraint uk_requirement_template_nodes_sort unique (template_phase_id, sort_order)
);

create index idx_requirement_template_nodes_phase_id on requirement_template_nodes (template_phase_id);
create index idx_requirement_template_nodes_role_id on requirement_template_nodes (role_id);
create index idx_requirement_template_nodes_series on requirement_template_nodes (series);

-- ---------------------------------------------------------------------------
-- 4. requirement_template_node_skills
-- ---------------------------------------------------------------------------
create table requirement_template_node_skills (
    id                        uuid            primary key default gen_random_uuid(),
    template_node_id          uuid            not null references requirement_template_nodes (id),
    skill_id                  uuid            not null references skills (id),
    sort_order                integer         not null default 0,
    is_default                boolean         not null default false,
    created_at                timestamptz     not null default now(),
    updated_at                timestamptz     not null default now(),
    created_by                uuid            references users (id),
    updated_by                uuid            references users (id),
    deleted_at                timestamptz,
    extra                     jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_template_node_skills unique (template_node_id, skill_id)
);

create index idx_requirement_template_node_skills_node_id on requirement_template_node_skills (template_node_id);
create index idx_requirement_template_node_skills_skill_id on requirement_template_node_skills (skill_id);
create index idx_requirement_template_node_skills_default on requirement_template_node_skills (template_node_id, is_default);

create unique index uk_requirement_template_node_skills_default_one
    on requirement_template_node_skills (template_node_id)
    where is_default = true and deleted_at is null;

-- ---------------------------------------------------------------------------
-- 5. requirements -> template binding
-- ---------------------------------------------------------------------------
alter table requirements
    add column template_id uuid references requirement_templates (id),
    add column template_name_snapshot varchar(128),
    add column template_version_snapshot integer;

create index idx_requirements_template_id on requirements (template_id);

-- ---------------------------------------------------------------------------
-- 6. seed default lifecycle template (aligned with current hard-coded config)
-- ---------------------------------------------------------------------------
insert into requirement_templates (
    id, template_key, name, description, version, status, is_default, extra
) values (
    '70000000-0000-0000-0000-000000000001',
    'prd-rnd',
    '产研需求',
    '标准产研需求模板，包含 5 个阶段与全部卡片。',
    1,
    'PUBLISHED',
    true,
    '{"seed":"V004","templateType":"prd-rnd","source":"full-lifecycle-template"}'::jsonb
)
on conflict (template_key, version) do update
set name = excluded.name,
    description = excluded.description,
    status = excluded.status,
    is_default = excluded.is_default,
    extra = excluded.extra,
    updated_at = now();

insert into requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order, extra
)
select seeded.id,
       seeded.template_id,
       r.id,
       seeded.phase_code,
       seeded.phase_name,
       seeded.phase_order,
       seeded.extra
from (
    values
        ('71000000-0000-0000-0000-000000000001'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PD',  'START',     '阶段一：需求启动', 1, '{"seed":"V004"}'::jsonb),
        ('71000000-0000-0000-0000-000000000002'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PD',  'RESEARCH',  '阶段二：需求预研', 2, '{"seed":"V004"}'::jsonb),
        ('71000000-0000-0000-0000-000000000003'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'PM',  'DESIGN',    '阶段三：深化设计', 3, '{"seed":"V004"}'::jsonb),
        ('71000000-0000-0000-0000-000000000004'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'DEV', 'IMPLEMENT', '阶段四：需求实施', 4, '{"seed":"V004"}'::jsonb),
        ('71000000-0000-0000-0000-000000000005'::uuid, '70000000-0000-0000-0000-000000000001'::uuid, 'QC',  'RELEASE',   '阶段五：需求发布', 5, '{"seed":"V004"}'::jsonb)
) seeded(id, template_id, owner_role_key, phase_code, phase_name, phase_order, extra)
join roles r on r.role_key = seeded.owner_role_key
on conflict (template_id, phase_code) do nothing;

insert into requirement_template_nodes (
    id, template_phase_id, role_id, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra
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
       seeded.extra
from (
    values
        ('72000000-0000-0000-0000-000000000001'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P1', '需求调研',         'P', 'WORKFLOW_CARD', 1, true,  '请完成需求调研', '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000002'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P2', '竞品分析',         'P', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000003'::uuid, '71000000-0000-0000-0000-000000000001'::uuid, 'PD',  'P3', '需求文档生成',     'P', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),

        ('72000000-0000-0000-0000-000000000004'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'PD',  'P5', 'PRD 持续精化',     'P', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000005'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'UI',  'D1', 'UI 框架预研',      'D', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000006'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'DEV', 'V1', '技术架构预研',     'V', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000007'::uuid, '71000000-0000-0000-0000-000000000002'::uuid, 'QC',  'T1', '测试策略预研',     'T', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),

        ('72000000-0000-0000-0000-000000000008'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'PM',  'M1', '需求排期',         'M', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000009'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'UI',  'D2', '高保真 UI 设计',   'D', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000010'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'DEV', 'V2', '技术方案确认',     'V', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000011'::uuid, '71000000-0000-0000-0000-000000000003'::uuid, 'QC',  'T2', '测试用例详化',     'T', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),

        ('72000000-0000-0000-0000-000000000012'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'DEV', 'V3', '代码实现与审查',   'V', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000013'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'QC',  'T3', '逐模块测试',       'T', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000014'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'PD',  'P7', 'PD 验收',         'P', 'WORKFLOW_CARD', 3, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000015'::uuid, '71000000-0000-0000-0000-000000000004'::uuid, 'UI',  'D3', 'UI 验收',         'D', 'WORKFLOW_CARD', 4, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),

        ('72000000-0000-0000-0000-000000000016'::uuid, '71000000-0000-0000-0000-000000000005'::uuid, 'QC',  'T4', '最终回归测试',     'T', 'WORKFLOW_CARD', 1, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb),
        ('72000000-0000-0000-0000-000000000017'::uuid, '71000000-0000-0000-0000-000000000005'::uuid, 'DEV', 'V4', '安全合规扫描',     'V', 'WORKFLOW_CARD', 2, true,  null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004"}'::jsonb)
) seeded(id, template_phase_id, role_key, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra)
join roles r on r.role_key = seeded.role_key
on conflict (template_phase_id, node_code) do nothing;

insert into requirement_template_node_skills (
    id, template_node_id, skill_id, sort_order, is_default, extra
)
select seeded.id,
       seeded.template_node_id,
       s.id,
       seeded.sort_order,
       seeded.is_default,
       seeded.extra
from (
    values
        ('73000000-0000-0000-0000-000000000001'::uuid, '72000000-0000-0000-0000-000000000002'::uuid, 'competitive-research',                   1, true,  '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000002'::uuid, '72000000-0000-0000-0000-000000000003'::uuid, 'ai-capability-spec',                    1, true,  '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000003'::uuid, '72000000-0000-0000-0000-000000000004'::uuid, 'figma-make-design-spec',                1, true,  '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000004'::uuid, '72000000-0000-0000-0000-000000000004'::uuid, 'test-cases',                            2, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000005'::uuid, '72000000-0000-0000-0000-000000000006'::uuid, 'trace',                                 1, true,  '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000006'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'ai-test-orchestrator',                  1, true,  '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000007'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'requirement-analyzer',                  2, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000008'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-design',                      3, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000009'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-writer',                      4, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000010'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'test-case-generation',                  5, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000011'::uuid, '72000000-0000-0000-0000-000000000007'::uuid, 'incremental-coverage-test-generator',   6, false, '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000012'::uuid, '72000000-0000-0000-0000-000000000010'::uuid, 'technical-doc',                         1, true,  '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000013'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'audit',                                 1, true,  '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000014'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'coder',                                 2, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000015'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'guard',                                 3, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000016'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'qa',                                    4, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000017'::uuid, '72000000-0000-0000-0000-000000000012'::uuid, 'ship',                                  5, false, '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000018'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'ai-test-orchestrator',                  1, true,  '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000019'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'requirement-analyzer',                  2, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000020'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'test-point-analyzer',                   3, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000021'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'test-report-analyzer',                  4, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000022'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'locust-load-tester',                    5, false, '{"seed":"V004"}'::jsonb),
        ('73000000-0000-0000-0000-000000000023'::uuid, '72000000-0000-0000-0000-000000000013'::uuid, 'lark-report-publisher',                 6, false, '{"seed":"V004"}'::jsonb),

        ('73000000-0000-0000-0000-000000000024'::uuid, '72000000-0000-0000-0000-000000000017'::uuid, 'security-compliance-review',            1, true,  '{"seed":"V004"}'::jsonb)
) seeded(id, template_node_id, skill_key, sort_order, is_default, extra)
join skills s on s.skill_key = seeded.skill_key
on conflict (template_node_id, skill_id) do nothing;

insert into requirement_templates (
    id, template_key, name, description, version, status, is_default, extra
) values (
    '70000000-0000-0000-0000-000000000002',
    'quick-demand',
    '快速需求',
    '快速需求模板，覆盖需求启动、需求实施、需求发布三个阶段。',
    1,
    'PUBLISHED',
    false,
    '{"seed":"V004","templateType":"quick-demand"}'::jsonb
)
on conflict (template_key, version) do update
set name = excluded.name,
    description = excluded.description,
    status = excluded.status,
    is_default = excluded.is_default,
    extra = excluded.extra,
    updated_at = now();

insert into requirement_template_phases (
    id, template_id, owner_role_id, phase_code, phase_name, phase_order, extra
)
select seeded.id,
       seeded.template_id,
       r.id,
       seeded.phase_code,
       seeded.phase_name,
       seeded.phase_order,
       seeded.extra
from (
    values
        ('71000000-0000-0000-0000-000000000101'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'PD',  'START',     '阶段一：需求启动', 1, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('71000000-0000-0000-0000-000000000102'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'DEV', 'IMPLEMENT', '阶段二：需求实施', 2, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('71000000-0000-0000-0000-000000000103'::uuid, '70000000-0000-0000-0000-000000000002'::uuid, 'QC',  'RELEASE',   '阶段三：需求发布', 3, '{"seed":"V004","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_id, owner_role_key, phase_code, phase_name, phase_order, extra)
join roles r on r.role_key = seeded.owner_role_key
on conflict (template_id, phase_code) do nothing;

insert into requirement_template_nodes (
    id, template_phase_id, role_id, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra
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
       seeded.extra
from (
    values
        ('72000000-0000-0000-0000-000000000101'::uuid, '71000000-0000-0000-0000-000000000101'::uuid, 'PD',  'P3', '需求文档生成',   'P', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),

        ('72000000-0000-0000-0000-000000000102'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'DEV', 'V1', '技术架构预研',   'V', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000103'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'QC',  'T1', '测试策略预研',   'T', 'WORKFLOW_CARD', 2, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000104'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'DEV', 'V3', '代码实现与审查', 'V', 'WORKFLOW_CARD', 3, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000105'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'QC',  'T3', '逐模块测试',     'T', 'WORKFLOW_CARD', 4, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000106'::uuid, '71000000-0000-0000-0000-000000000102'::uuid, 'PD',  'P7', 'PD 验收',       'P', 'WORKFLOW_CARD', 5, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),

        ('72000000-0000-0000-0000-000000000107'::uuid, '71000000-0000-0000-0000-000000000103'::uuid, 'QC',  'T4', '最终回归测试',   'T', 'WORKFLOW_CARD', 1, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('72000000-0000-0000-0000-000000000108'::uuid, '71000000-0000-0000-0000-000000000103'::uuid, 'DEV', 'V4', '安全合规扫描',   'V', 'WORKFLOW_CARD', 2, true, null, '{}'::jsonb, '{}'::jsonb, '{"seed":"V004","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_phase_id, role_key, node_code, title, series, node_type, sort_order, can_skip, prompt_template, input_context, output_summary, extra)
join roles r on r.role_key = seeded.role_key
on conflict (template_phase_id, node_code) do nothing;

insert into requirement_template_node_skills (
    id, template_node_id, skill_id, sort_order, is_default, extra
)
select seeded.id,
       seeded.template_node_id,
       s.id,
       seeded.sort_order,
       seeded.is_default,
       seeded.extra
from (
    values
        ('73000000-0000-0000-0000-000000000101'::uuid, '72000000-0000-0000-0000-000000000101'::uuid, 'ai-capability-spec',                  1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000102'::uuid, '72000000-0000-0000-0000-000000000102'::uuid, 'trace',                               1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000103'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'ai-test-orchestrator',                1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000104'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'requirement-analyzer',                2, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000105'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-design',                    3, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000106'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-writer',                    4, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000107'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'test-case-generation',                5, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000108'::uuid, '72000000-0000-0000-0000-000000000103'::uuid, 'incremental-coverage-test-generator', 6, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000109'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'audit',                               1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000110'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'coder',                               2, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000111'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'guard',                               3, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000112'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'qa',                                  4, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000113'::uuid, '72000000-0000-0000-0000-000000000104'::uuid, 'ship',                                5, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000114'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'ai-test-orchestrator',                1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000115'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'requirement-analyzer',                2, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000116'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'test-point-analyzer',                 3, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000117'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'test-report-analyzer',                4, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000118'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'locust-load-tester',                  5, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000119'::uuid, '72000000-0000-0000-0000-000000000105'::uuid, 'lark-report-publisher',               6, false, '{"seed":"V004","templateType":"quick-demand"}'::jsonb),
        ('73000000-0000-0000-0000-000000000120'::uuid, '72000000-0000-0000-0000-000000000108'::uuid, 'security-compliance-review',          1, true,  '{"seed":"V004","templateType":"quick-demand"}'::jsonb)
) seeded(id, template_node_id, skill_key, sort_order, is_default, extra)
join skills s on s.skill_key = seeded.skill_key
on conflict (template_node_id, skill_id) do nothing;
