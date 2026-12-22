-- AICP v1 MVP 初始建表（依据 docs/database/database-design-mvp.md）

create extension if not exists "pgcrypto";
create extension if not exists "pg_trgm";

-- ---------------------------------------------------------------------------
-- 1. users
-- ---------------------------------------------------------------------------
create table users (
    id              uuid            primary key default gen_random_uuid(),
    user_key        varchar(64)     not null,
    username        varchar(64)     not null,
    department      varchar(128),
    status          varchar(16)     not null
                    check (status in ('ACTIVE', 'INACTIVE')),
    last_login_at   timestamptz,
    created_at      timestamptz     not null default now(),
    updated_at      timestamptz     not null default now(),
    created_by      uuid            references users (id),
    updated_by      uuid            references users (id),
    deleted_at      timestamptz,
    extra           jsonb           not null default '{}'::jsonb,
    constraint uk_users_user_key unique (user_key)
);

create index idx_users_status on users (status);

-- 允许多行 username=''（SSO 占位）；仅非空 username 唯一
create unique index uk_users_username_nonempty on users (username) where username <> '';

-- ---------------------------------------------------------------------------
-- 2. roles
-- ---------------------------------------------------------------------------
create table roles (
    id              uuid            primary key default gen_random_uuid(),
    role_key        varchar(64)     not null,
    name            varchar(64)     not null,
    description     text,
    status          varchar(16)     not null
                    check (status in ('ACTIVE', 'INACTIVE')),
    sort_order      integer         not null default 0,
    created_at      timestamptz     not null default now(),
    updated_at      timestamptz     not null default now(),
    created_by      uuid            references users (id),
    updated_by      uuid            references users (id),
    deleted_at      timestamptz,
    extra           jsonb           not null default '{}'::jsonb,
    constraint uk_roles_role_key unique (role_key)
);

create index idx_roles_status on roles (status);

-- ---------------------------------------------------------------------------
-- 3. skills
-- ---------------------------------------------------------------------------
create table skills (
    id                      uuid            primary key default gen_random_uuid(),
    skill_key               varchar(128)    not null,
    name                    varchar(128)    not null,
    display_name            varchar(128),
    category                varchar(64),
    description             text,
    version                 varchar(32)     not null default '1.0.0',
    status                  varchar(16)     not null
                            check (status in ('ACTIVE', 'INACTIVE')),
    input_schema            jsonb           not null default '{}'::jsonb,
    output_schema           jsonb           not null default '{}'::jsonb,
    default_prompt_template text,
    timeout_seconds         integer         not null default 300,
    created_at              timestamptz     not null default now(),
    updated_at              timestamptz     not null default now(),
    created_by              uuid            references users (id),
    updated_by              uuid            references users (id),
    deleted_at              timestamptz,
    extra                   jsonb           not null default '{}'::jsonb,
    constraint uk_skills_skill_key unique (skill_key)
);

create index idx_skills_status on skills (status);
create index idx_skills_category on skills (category);

-- ---------------------------------------------------------------------------
-- 4. documents（author_user_id 外键在 users 建表后补充）
-- ---------------------------------------------------------------------------
create table documents (
    id                  uuid            primary key default gen_random_uuid(),
    doc_key             varchar(128)    not null,
    version_no          integer         not null default 1,
    biz_type            varchar(32)     not null
                        check (biz_type in ('PROJECT', 'REQUIREMENT', 'PHASE', 'NODE', 'REQUIREMENT_TASK')),
    biz_id              uuid            not null,
    author_user_id      uuid,
    doc_type            varchar(32)     not null
                        check (doc_type in (
                            'PRD', 'RESEARCH', 'ANALYSIS', 'UI_SPEC', 'TECH_SPEC',
                            'TEST_PLAN', 'TASK_OUTPUT', 'MEETING_NOTE', 'GENERIC'
                        )),
    title               varchar(256)    not null,
    format              varchar(16)     not null default 'MARKDOWN',
    content             jsonb           not null default '{}'::jsonb,
    summary             text,
    plain_text          text,
    file_url            text,
    checksum            varchar(128),
    published_at        timestamptz,
    created_at          timestamptz     not null default now(),
    updated_at          timestamptz     not null default now(),
    created_by          uuid            references users (id),
    updated_by          uuid            references users (id),
    deleted_at          timestamptz,
    extra               jsonb           not null default '{}'::jsonb,
    constraint uk_documents_doc_key_version unique (doc_key, version_no)
);

create index idx_documents_biz_type_biz_id on documents (biz_type, biz_id);
create index idx_documents_doc_type on documents (doc_type);
create index idx_documents_author_user_id on documents (author_user_id);
create index gin_documents_content on documents using gin (content);

alter table documents
    add constraint fk_documents_author_user
    foreign key (author_user_id) references users (id);

-- ---------------------------------------------------------------------------
-- 5. document_histories
-- ---------------------------------------------------------------------------
create table document_histories (
    id              uuid            primary key default gen_random_uuid(),
    document_id     uuid            not null references documents (id),
    action          varchar(32)     not null
                    check (action in ('CREATE', 'UPDATE', 'PUBLISH', 'ARCHIVE')),
    snapshot        jsonb           not null,
    remark          text,
    created_at      timestamptz     not null default now(),
    updated_at      timestamptz     not null default now(),
    created_by      uuid            references users (id),
    updated_by      uuid            references users (id),
    deleted_at      timestamptz,
    extra           jsonb           not null default '{}'::jsonb
);

create index idx_document_histories_document_id_created_at
    on document_histories (document_id, created_at desc);

-- ---------------------------------------------------------------------------
-- 6. projects
-- ---------------------------------------------------------------------------
create table projects (
    id              uuid            primary key default gen_random_uuid(),
    project_key     varchar(64)     not null,
    owner_user_id   uuid,
    name            varchar(128)    not null,
    description     text,
    status          varchar(16)     not null
                    check (status in ('TODO', 'DOING', 'DONE')),
    start_date      date,
    end_date        date,
    meta            jsonb           not null default '{}'::jsonb,
    created_at      timestamptz     not null default now(),
    updated_at      timestamptz     not null default now(),
    created_by      uuid            references users (id),
    updated_by      uuid            references users (id),
    deleted_at      timestamptz,
    extra           jsonb           not null default '{}'::jsonb,
    constraint uk_projects_project_key unique (project_key)
);

create index idx_projects_status on projects (status);
create index idx_projects_owner_user_id on projects (owner_user_id);

alter table projects
    add constraint fk_projects_owner_user
    foreign key (owner_user_id) references users (id);

-- ---------------------------------------------------------------------------
-- 7. requirements
-- ---------------------------------------------------------------------------
create table requirements (
    id                  uuid            primary key default gen_random_uuid(),
    requirement_no      varchar(32)     not null,
    project_id          uuid            not null references projects (id),
    pm_user_id          uuid,
    proposer_user_id    uuid,
    title               varchar(256)    not null,
    description         text            not null,
    priority            varchar(8)      not null default 'P2'
                        check (priority in ('P0', 'P1', 'P2', 'P3')),
    status              varchar(16)     not null
                        check (status in ('PENDING', 'ACTIVE', 'DONE', 'TERMINATED')),
    current_phase_code  varchar(32)     not null
                        check (current_phase_code in ('START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'RELEASE')),
    expected_release_at timestamptz,
    started_at          timestamptz,
    completed_at        timestamptz,
    terminated_at       timestamptz,
    created_at          timestamptz     not null default now(),
    updated_at          timestamptz     not null default now(),
    created_by          uuid            references users (id),
    updated_by          uuid            references users (id),
    deleted_at          timestamptz,
    extra               jsonb           not null default '{}'::jsonb,
    constraint uk_requirements_requirement_no unique (requirement_no)
);

create index idx_requirements_project_status on requirements (project_id, status);
create index idx_requirements_project_priority on requirements (project_id, priority);
create index idx_requirements_current_phase_code on requirements (current_phase_code);
create index idx_requirements_pm_user_id on requirements (pm_user_id);

alter table requirements
    add constraint fk_requirements_pm_user foreign key (pm_user_id) references users (id);

alter table requirements
    add constraint fk_requirements_proposer_user foreign key (proposer_user_id) references users (id);

-- ---------------------------------------------------------------------------
-- 8. requirement_participants
-- ---------------------------------------------------------------------------
create table requirement_participants (
    id              uuid            primary key default gen_random_uuid(),
    requirement_id  uuid            not null references requirements (id),
    user_id         uuid            not null references users (id),
    role_id         uuid            not null references roles (id),
    member_type     varchar(20)     not null default 'PARTICIPANT',
    is_primary      boolean         not null default false,
    sort_order      integer         not null default 0,
    joined_at       timestamptz,
    created_at      timestamptz     not null default now(),
    updated_at      timestamptz     not null default now(),
    created_by      uuid            references users (id),
    updated_by      uuid            references users (id),
    deleted_at      timestamptz,
    extra           jsonb           not null default '{}'::jsonb
);

comment on column requirement_participants.member_type is
'Requirement member type: OWNER=负责人, PARTICIPANT=参与者, WATCHER=关注者';

create index idx_requirement_participants_requirement_id on requirement_participants (requirement_id);
create index idx_requirement_participants_user_id on requirement_participants (user_id);
create index idx_requirement_participants_role_id on requirement_participants (role_id);
create index idx_requirement_participants_requirement_role on requirement_participants (requirement_id, role_id);
create index idx_requirement_participants_user_member_type on requirement_participants (user_id, member_type) where deleted_at is null;
create index idx_requirement_participants_req_member_type on requirement_participants (requirement_id, member_type) where deleted_at is null;

-- ---------------------------------------------------------------------------
-- 9. requirement_phases
-- ---------------------------------------------------------------------------
create table requirement_phases (
    id                  uuid            primary key default gen_random_uuid(),
    requirement_id      uuid            not null references requirements (id),
    owner_role_id       uuid            references roles (id),
    phase_code          varchar(32)     not null
                        check (phase_code in ('START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'RELEASE')),
    phase_name          varchar(64)     not null,
    phase_order         smallint        not null
                        check (phase_order between 1 and 5),
    status              varchar(16)     not null
                        check (status in ('PENDING', 'ACTIVE', 'DONE', 'TERMINATED')),
    progress_percent    numeric(5,2)    not null default 0,
    started_at          timestamptz,
    completed_at        timestamptz,
    summary             text,
    created_at          timestamptz     not null default now(),
    updated_at          timestamptz     not null default now(),
    created_by          uuid            references users (id),
    updated_by          uuid            references users (id),
    deleted_at          timestamptz,
    extra               jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_phases_req_code unique (requirement_id, phase_code),
    constraint uk_requirement_phases_req_order unique (requirement_id, phase_order)
);

create index idx_requirement_phases_requirement_id on requirement_phases (requirement_id);
create index idx_requirement_phases_status on requirement_phases (status);
create index idx_requirement_phases_owner_role_id on requirement_phases (owner_role_id);

-- ---------------------------------------------------------------------------
-- 10. requirement_nodes
-- ---------------------------------------------------------------------------
create table requirement_nodes (
    id                      uuid            primary key default gen_random_uuid(),
    requirement_id          uuid            not null references requirements (id),
    requirement_phase_id    uuid            not null references requirement_phases (id),
    role_id                 uuid            not null references roles (id),
    assignee_user_id        uuid            references users (id),
    skill_id                uuid            references skills (id),
    node_code               varchar(16)     not null,
    title                   varchar(128)    not null,
    node_type               varchar(32)     not null,
    status                  varchar(16)     not null
                            check (status in ('pending', 'active', 'done', 'skipped')),
    sort_order              integer         not null,
    can_skip                boolean         not null default true,
    prompt_template         text,
    input_context           jsonb           not null default '{}'::jsonb,
    output_summary          jsonb           not null default '{}'::jsonb,
    started_at              timestamptz,
    completed_at            timestamptz,
    created_at              timestamptz     not null default now(),
    updated_at              timestamptz     not null default now(),
    created_by              uuid            references users (id),
    updated_by              uuid            references users (id),
    deleted_at              timestamptz,
    extra                   jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_nodes_phase_code unique (requirement_phase_id, node_code),
    constraint uk_requirement_nodes_phase_sort unique (requirement_phase_id, sort_order)
);

create index idx_requirement_nodes_requirement_id on requirement_nodes (requirement_id);
create index idx_requirement_nodes_phase_id on requirement_nodes (requirement_phase_id);
create index idx_requirement_nodes_role_id on requirement_nodes (role_id);
create index idx_requirement_nodes_assignee_user_id on requirement_nodes (assignee_user_id);
create index idx_requirement_nodes_skill_id on requirement_nodes (skill_id);
create index idx_requirement_nodes_status on requirement_nodes (status);

-- ---------------------------------------------------------------------------
-- 11. requirement_tasks
-- ---------------------------------------------------------------------------
create table requirement_tasks (
    id                      uuid            primary key default gen_random_uuid(),
    task_no                 varchar(32)     not null,
    requirement_id          uuid            not null references requirements (id),
    requirement_node_id     uuid            not null references requirement_nodes (id),
    skill_id                uuid            references skills (id),
    triggered_by_user_id    uuid            references users (id),
    task_type               varchar(32)     not null default 'EXECUTE_SKILL',
    prompt                  text            not null,
    input_payload           jsonb           not null default '{}'::jsonb,
    result_summary          jsonb           not null default '{}'::jsonb,
    generated_material      jsonb           not null default '[]'::jsonb,
    status                  varchar(16)     not null
                            check (status in ('pending', 'running', 'success', 'failed', 'cancelled')),
    trigger_source          varchar(32)     not null default 'USER',
    external_run_id         varchar(128),
    started_at              timestamptz,
    finished_at             timestamptz,
    duration_ms             bigint,
    error_message           text,
    created_at              timestamptz     not null default now(),
    updated_at              timestamptz     not null default now(),
    created_by              uuid            references users (id),
    updated_by              uuid            references users (id),
    deleted_at              timestamptz,
    extra                   jsonb           not null default '{}'::jsonb,
    constraint uk_requirement_tasks_task_no unique (task_no)
);

create index idx_requirement_tasks_requirement_id on requirement_tasks (requirement_id);
create index idx_requirement_tasks_requirement_node_id on requirement_tasks (requirement_node_id);
create index idx_requirement_tasks_skill_id on requirement_tasks (skill_id);
create index idx_requirement_tasks_triggered_by_user_id on requirement_tasks (triggered_by_user_id);
create index idx_requirement_tasks_status_created_at on requirement_tasks (status, created_at desc);

-- ---------------------------------------------------------------------------
-- 12. requirement_assets
-- ---------------------------------------------------------------------------
create table requirement_assets (
    id                      uuid            primary key default gen_random_uuid(),
    requirement_id          uuid            not null references requirements (id),
    project_id              uuid            not null references projects (id),
    requirement_phase_id    uuid            references requirement_phases (id),
    requirement_node_id     uuid            references requirement_nodes (id),
    requirement_task_id     uuid            references requirement_tasks (id),
    document_id             uuid            references documents (id),
    asset_type              varchar(32)     not null
                            check (asset_type in (
                                'DOCUMENT', 'ATTACHMENT', 'LINK', 'IMAGE', 'ARCHIVE', 'TASK_OUTPUT'
                            )),
    title                   varchar(256)    not null,
    description             text,
    storage_url             text,
    mime_type               varchar(128),
    size_bytes              bigint,
    source_type             varchar(32)     not null default 'TASK',
    sort_order              integer         not null default 0,
    tags                    jsonb           not null default '[]'::jsonb,
    is_latest               boolean         not null default true,
    created_at              timestamptz     not null default now(),
    updated_at              timestamptz     not null default now(),
    created_by              uuid            references users (id),
    updated_by              uuid            references users (id),
    deleted_at              timestamptz,
    extra                   jsonb           not null default '{}'::jsonb
);

create index idx_requirement_assets_requirement_id on requirement_assets (requirement_id);
create index idx_requirement_assets_project_id on requirement_assets (project_id);
create index idx_requirement_assets_requirement_phase_id on requirement_assets (requirement_phase_id);
create index idx_requirement_assets_requirement_node_id on requirement_assets (requirement_node_id);
create index idx_requirement_assets_requirement_task_id on requirement_assets (requirement_task_id);
create index idx_requirement_assets_document_id on requirement_assets (document_id);

-- ---------------------------------------------------------------------------
-- 预置角色（与 §4.1.2 一致）
-- ---------------------------------------------------------------------------
insert into roles (role_key, name, description, status, sort_order)
values
    ('PM',  'PM',  '项目经理',     'ACTIVE', 1),
    ('PD',  'PD',  '产品设计',     'ACTIVE', 2),
    ('UI',  'UI',  'UI 设计',     'ACTIVE', 3),
    ('FE',  'FE',  '前端开发',     'ACTIVE', 4),
    ('WBE', 'WBE', 'Web 后端开发', 'ACTIVE', 5),
    ('BE',  'BE',  '后端开发',     'ACTIVE', 6),
    ('QC',  'QC',  '测试',       'ACTIVE', 7),
    ('AI',  'AI',  'AI 工程',     'ACTIVE', 8),
    ('SEC', 'SEC', '安全',       'ACTIVE', 9),
    ('RC',  'RC',  '发布协调',     'ACTIVE', 10);
