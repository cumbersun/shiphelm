-- 用例管理平台 · 批次一建表（技术方案 v18 §6）
-- 执行方式：人工 psql，依赖序即本文件顺序；只前滚不回滚（§17 步 2）。
-- 惯例：UUID 主键 gen_random_uuid()、TIMESTAMPTZ、软删 deleted_at、行级乐观锁 version、
--       partial unique（WHERE deleted_at IS NULL）；space_id 仅主对象（case_modules/case_sets）持有。

create extension if not exists "pgcrypto";

-- ============ 字典与配置 ============

create table if not exists case_tags (
    id          uuid primary key default gen_random_uuid(),
    business_id uuid not null references business(id) on delete cascade,
    name        varchar(60) not null,
    status      varchar(16) not null default 'ACTIVE',
    merged_into uuid references case_tags(id),
    version     bigint not null default 1,
    created_by  uuid references users(id),
    updated_by  uuid references users(id),
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    deleted_at  timestamptz,
    constraint ck_case_tags_name check (length(btrim(name)) > 0),
    constraint ck_case_tags_status check (status in ('ACTIVE','PENDING','DISABLED'))
);
create unique index if not exists uq_case_tags_business_name
    on case_tags (business_id, lower(name)) where deleted_at is null;

create table if not exists case_field_defs (
    id            uuid primary key default gen_random_uuid(),
    business_id   uuid not null references business(id) on delete cascade,
    field_key     varchar(60) not null,
    field_type    varchar(16) not null,
    required      boolean not null default false,
    options       jsonb not null default '[]'::jsonb,
    default_value varchar(200) not null default '',
    disabled      boolean not null default false,
    fill_guide    varchar(500) not null default '',
    version       bigint not null default 1,
    created_by    uuid references users(id),
    updated_by    uuid references users(id),
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    deleted_at    timestamptz,
    constraint ck_case_field_defs_type check (field_type in ('text','select','multi','date'))
);
create unique index if not exists uq_case_field_defs_business_key
    on case_field_defs (business_id, field_key) where deleted_at is null;

create table if not exists case_business_settings (
    business_id        uuid primary key references business(id) on delete cascade,
    unknown_tag_policy varchar(20) not null default 'PENDING_REVIEW',
    updated_by         uuid references users(id),
    updated_at         timestamptz not null default now(),
    constraint ck_case_business_settings_tag_policy
        check (unknown_tag_policy in ('AUTO_CREATE','REJECT','PENDING_REVIEW'))
);

-- ============ 模块树与用例集 ============

create table if not exists case_modules (
    id           uuid primary key default gen_random_uuid(),
    space_id     uuid not null references spaces(id) on delete cascade,
    business_id  uuid not null references business(id) on delete cascade,
    catalog_type varchar(16) not null,
    parent_id    uuid references case_modules(id),
    name         varchar(60) not null,
    sort_key     varchar(64) not null default 'n',
    is_system    boolean not null default false, -- 默认「未分类」模块：不可删不可改名
    version      bigint not null default 1,
    created_by   uuid references users(id),
    updated_by   uuid references users(id),
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    deleted_at   timestamptz,
    constraint ck_case_modules_name check (length(btrim(name)) > 0),
    constraint ck_case_modules_catalog check (catalog_type in ('REQUIREMENT','BASELINE'))
);
create unique index if not exists uq_case_modules_sibling_name
    on case_modules (space_id, business_id, catalog_type, coalesce(parent_id,'00000000-0000-0000-0000-000000000000'::uuid), lower(name))
    where deleted_at is null;
create index if not exists idx_case_modules_scope
    on case_modules (space_id, business_id, catalog_type) where deleted_at is null;

create table if not exists case_sets (
    id                        uuid primary key default gen_random_uuid(),
    space_id                  uuid not null references spaces(id) on delete cascade,
    business_id               uuid not null references business(id) on delete cascade,
    module_id                 uuid not null references case_modules(id),
    catalog_type              varchar(16) not null,
    requirement_id            uuid, -- REQUIREMENT 必填（逻辑校验，无硬外键：需求软删恢复后自然复原，§10.7）
    name                      varchar(120) not null,
    owner_id                  uuid references users(id),
    status                    varchar(16) not null default 'DRAFT',
    effective_review_status   varchar(16) not null default 'NONE',
    approved_effective_count  integer not null default 0,
    active_case_count         integer not null default 0,
    blocking_op               varchar(24),
    blocking_since            timestamptz,
    blocking_task_id          varchar(64),
    head_version              bigint not null default 0,
    commit_seq                bigint not null default 0,
    last_published_commit_seq bigint not null default 0,
    next_display_no           bigint not null default 1,
    version                   bigint not null default 1,
    created_by                uuid references users(id),
    updated_by                uuid references users(id),
    created_at                timestamptz not null default now(),
    updated_at                timestamptz not null default now(),
    deleted_at                timestamptz,
    constraint ck_case_sets_name check (length(btrim(name)) > 0),
    constraint ck_case_sets_catalog check (catalog_type in ('REQUIREMENT','BASELINE')),
    constraint ck_case_sets_status check (status in ('DRAFT','ACTIVE','ARCHIVED')),
    constraint ck_case_sets_review check (effective_review_status in ('NONE','IN_REVIEW','NEED_FIX','APPROVED')),
    constraint ck_case_sets_blocking check (blocking_op is null or blocking_op in ('IMPORTING','REVIEW_ACTIVATING','HASH_MIGRATING'))
);
create unique index if not exists uq_case_sets_module_name
    on case_sets (module_id, lower(name)) where deleted_at is null;
create index if not exists idx_case_sets_scope
    on case_sets (space_id, business_id, catalog_type) where deleted_at is null;
create index if not exists idx_case_sets_requirement
    on case_sets (requirement_id) where deleted_at is null and requirement_id is not null;

create table if not exists case_groups (
    id          uuid primary key default gen_random_uuid(),
    set_id      uuid not null references case_sets(id) on delete cascade,
    parent_id   uuid references case_groups(id),
    name        varchar(120) not null,
    description text not null default '', -- 分组级交接上下文（aacw 接口前提块等，FR11）
    sort_key    varchar(64) not null default 'n',
    created_by  uuid references users(id),
    updated_by  uuid references users(id),
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    deleted_at  timestamptz,
    constraint ck_case_groups_name check (length(btrim(name)) > 0)
);
create index if not exists idx_case_groups_set on case_groups (set_id) where deleted_at is null;

-- ============ 用例与版本 ============

create table if not exists cases (
    id                    uuid primary key default gen_random_uuid(),
    set_id                uuid not null references case_sets(id) on delete cascade,
    group_id              uuid references case_groups(id),
    display_no            bigint not null,
    title                 varchar(300) not null,
    precondition          text not null default '',
    steps                 jsonb not null default '[]'::jsonb, -- [{sid,step,expected}]
    level                 varchar(8) not null default '',
    test_object           varchar(16) not null default '',
    test_type             varchar(32) not null default '',
    lifecycle             varchar(16) not null default 'ACTIVE',
    review_state          varchar(16) not null default 'UNSUBMITTED',
    effective_review_state varchar(16) not null default 'UNSUBMITTED',
    approved_case_version bigint,
    approved_content_hash varchar(64) not null default '',
    approved_hash_version integer,
    content_hash          varchar(64) not null default '',
    hash_version          integer not null default 1,
    custom_fields         jsonb not null default '{}'::jsonb,
    external_source       varchar(200) not null default '',
    external_id           varchar(200) not null default '',
    sort_key              varchar(64) not null default 'n',
    version               bigint not null default 1,
    created_by            uuid references users(id),
    updated_by            uuid references users(id),
    created_at            timestamptz not null default now(),
    updated_at            timestamptz not null default now(),
    deleted_at            timestamptz,
    delete_reason         varchar(300) not null default '',
    constraint ck_cases_title check (length(btrim(title)) > 0),
    constraint ck_cases_lifecycle check (lifecycle in ('DRAFT','ACTIVE','DEPRECATED')),
    constraint ck_cases_review check (review_state in ('UNSUBMITTED','IN_REVIEW','NEED_FIX','APPROVED')),
    constraint ck_cases_effective check (effective_review_state in ('UNSUBMITTED','IN_REVIEW','NEED_FIX','APPROVED'))
);
create unique index if not exists uq_cases_external
    on cases (set_id, external_source, external_id)
    where deleted_at is null and external_source <> '' and external_id <> '';
create index if not exists idx_cases_set_group on cases (set_id, group_id) where deleted_at is null;
create index if not exists idx_cases_custom_fields on cases using gin (custom_fields jsonb_path_ops);

create table if not exists case_tag_bindings (
    case_id    uuid not null references cases(id) on delete cascade,
    tag_id     uuid not null references case_tags(id) on delete cascade,
    created_at timestamptz not null default now(),
    primary key (case_id, tag_id)
);

create table if not exists case_versions (
    id            uuid primary key default gen_random_uuid(),
    case_id       uuid not null references cases(id) on delete cascade,
    version       bigint not null,
    content       jsonb not null, -- 全字段快照（含哈希与版本；不含 group_id/sort_key/lifecycle）
    source        varchar(24) not null,
    change_reason varchar(300) not null default '',
    commit_ref    varchar(64) not null default '',
    merge_detail  jsonb,
    created_by    uuid references users(id),
    created_at    timestamptz not null default now(),
    constraint ck_case_versions_source check (source in
        ('MANUAL','PROPOSAL_ACCEPT','IMPORT','IMPORT_REVERT','MCP','ROLLBACK','CONVERT','RESTORE','DELETE')),
    constraint uq_case_versions unique (case_id, version) -- 行级版本 1:1 不变式的存储面
);

create table if not exists case_commits (
    id            uuid primary key default gen_random_uuid(),
    set_id        uuid not null references case_sets(id) on delete cascade,
    commit_seq    bigint not null,
    source        varchar(24) not null,
    actor         uuid references users(id),
    touched_count integer not null default 0,
    created_at    timestamptz not null default now(),
    constraint uq_case_commits unique (set_id, commit_seq)
);

create table if not exists case_commit_cases (
    set_id     uuid not null,
    commit_seq bigint not null,
    case_id    uuid not null,
    primary key (set_id, commit_seq, case_id)
);
create index if not exists idx_case_commit_cases_case on case_commit_cases (case_id);

create table if not exists case_set_versions (
    id         uuid primary key default gen_random_uuid(),
    set_id     uuid not null references case_sets(id) on delete cascade,
    version    bigint not null,
    snapshot   jsonb not null, -- 分组树 + case_id→case_version 映射 + lifecycle 标 + 删除清单
    created_by uuid references users(id),
    created_at timestamptz not null default now(),
    constraint uq_case_set_versions unique (set_id, version)
);

create table if not exists case_set_structure_log (
    id         uuid primary key default gen_random_uuid(),
    set_id     uuid not null references case_sets(id) on delete cascade,
    commit_seq bigint not null,
    ops        jsonb not null,
    actor      uuid references users(id),
    created_at timestamptz not null default now()
);
create index if not exists idx_case_structure_log_set on case_set_structure_log (set_id, commit_seq);

create table if not exists case_drafts (
    id                     uuid primary key default gen_random_uuid(),
    set_id                 uuid not null references case_sets(id) on delete cascade,
    user_id                uuid not null references users(id) on delete cascade,
    patch                  jsonb not null default '{}'::jsonb,
    draft_base             jsonb not null default '{}'::jsonb, -- case_id → base_case_version
    draft_rev              bigint not null default 1,          -- 本人多会话乐观锁（If-Match）
    structure_base_version bigint not null default 0,          -- 结构基准（case_sets.version）
    updated_at             timestamptz not null default now(),
    created_at             timestamptz not null default now(),
    constraint uq_case_drafts unique (set_id, user_id)
);

-- ============ 提案（MCP 更新） ============

create table if not exists case_change_proposals (
    id               uuid primary key default gen_random_uuid(),
    set_id           uuid not null references case_sets(id) on delete cascade,
    request_id       varchar(128) not null,
    proposer         jsonb not null default '{}'::jsonb, -- 调用身份/委托人/来源任务
    base_set_version bigint not null default 0,
    status           varchar(16) not null default 'PENDING',
    decided_by       uuid references users(id),
    decided_at       timestamptz,
    decision         jsonb,
    created_at       timestamptz not null default now(),
    updated_at       timestamptz not null default now(),
    constraint ck_case_proposals_status check (status in ('PENDING','ACCEPTED','PARTIAL','REJECTED','EXPIRED'))
);
create index if not exists idx_case_proposals_set on case_change_proposals (set_id, status);

create table if not exists case_proposal_items (
    id                uuid primary key default gen_random_uuid(),
    proposal_id       uuid not null references case_change_proposals(id) on delete cascade,
    idx               integer not null,
    op                varchar(8) not null,
    case_id           uuid,
    external_id       varchar(200) not null default '',
    content           jsonb not null,
    base_case_version bigint,
    item_state        varchar(16) not null default 'PENDING',
    constraint ck_case_proposal_items_op check (op in ('CREATE','UPDATE','DELETE')),
    constraint ck_case_proposal_items_state check (item_state in ('PENDING','ACCEPTED','REJECTED','MERGED','CONFLICT')),
    constraint uq_case_proposal_items unique (proposal_id, idx)
);

-- ============ 评审 ============

create table if not exists case_reviews (
    id                  uuid primary key default gen_random_uuid(),
    set_id              uuid not null references case_sets(id) on delete cascade,
    scope               jsonb not null default '{}'::jsonb,
    owner_id            uuid not null references users(id),
    due_at              timestamptz,
    pass_rule           varchar(16) not null default 'OWNER_DECIDE', -- 2026-10-21 决议：默认负责人模式
    status              varchar(16) not null default 'OPEN',
    summary             jsonb,
    reminded_at         timestamptz,
    overdue_reminded_at timestamptz,
    created_by          uuid references users(id),
    created_at          timestamptz not null default now(),
    updated_at          timestamptz not null default now(),
    constraint ck_case_reviews_rule check (pass_rule in ('OWNER_DECIDE','REQUIRED_ALL')),
    constraint ck_case_reviews_status check (status in ('OPEN','CLOSED','WITHDRAWN'))
);
create unique index if not exists uq_case_reviews_open
    on case_reviews (set_id) where status = 'OPEN'; -- 每集合至多一个 OPEN 评审

create table if not exists case_review_scope_items (
    review_id             uuid not null references case_reviews(id) on delete cascade,
    case_id               uuid not null,
    anchored_case_version bigint not null,
    anchored_content_hash varchar(64) not null,
    anchored_hash_version integer not null default 1,
    deprecated_flag       boolean not null default false,
    primary key (review_id, case_id)
);
create index if not exists idx_case_review_scope_case on case_review_scope_items (case_id);

create table if not exists case_review_participants (
    id             uuid primary key default gen_random_uuid(),
    review_id      uuid not null references case_reviews(id) on delete cascade,
    user_id        uuid not null references users(id),
    required       boolean not null default false,
    progress       varchar(16) not null default 'PENDING',
    scope_case_ids uuid[] not null default '{}', -- 负责范围（分配时物化快照，#95）
    waive_reason   varchar(300) not null default '',
    constraint ck_case_participants_progress check (progress in ('PENDING','IN_PROGRESS','DONE','WAIVED')),
    constraint uq_case_participants unique (review_id, user_id)
);

create table if not exists case_review_marks (
    id                         uuid primary key default gen_random_uuid(),
    review_id                  uuid not null references case_reviews(id) on delete cascade,
    case_id                    uuid not null,
    case_version               bigint not null,
    anchored_content_hash      varchar(64) not null,
    anchored_hash_version      integer not null default 1,
    reviewer_id                uuid not null references users(id),
    mark                       varchar(16) not null,
    issue_type                 varchar(32) not null default '',
    assignee_id                uuid references users(id),
    blocking                   boolean not null default false,
    resolved_state             varchar(16) not null default 'OPEN',
    invalidated                boolean not null default false,
    invalidated_by_case_version bigint,
    created_at                 timestamptz not null default now(),
    updated_at                 timestamptz not null default now(),
    constraint ck_case_marks_mark check (mark in ('PASS','NEED_FIX','QUESTION')),
    constraint ck_case_marks_resolved check (resolved_state in ('OPEN','FIXED','CLOSED'))
);
create index if not exists idx_case_marks_review_case on case_review_marks (review_id, case_id);

create table if not exists case_review_comments (
    id          uuid primary key default gen_random_uuid(),
    review_id   uuid not null references case_reviews(id) on delete cascade,
    case_id     uuid not null,
    anchor      jsonb not null default '{}'::jsonb, -- 步骤 sid / 字段定位
    parent_id   uuid references case_review_comments(id),
    content     text not null,
    mentions    jsonb not null default '[]'::jsonb,
    attachments jsonb not null default '[]'::jsonb,
    resolved    boolean not null default false,
    created_by  uuid references users(id),
    created_at  timestamptz not null default now(),
    deleted_at  timestamptz
);
create index if not exists idx_case_comments_review on case_review_comments (review_id, case_id);

-- ============ 导入 / 导出 / MCP 请求 ============

create table if not exists case_import_batches (
    id             uuid primary key default gen_random_uuid(),
    set_id         uuid references case_sets(id),
    source         varchar(24) not null,
    source_ref     varchar(500) not null default '',
    raw_object_key varchar(300) not null default '',
    target         jsonb not null default '{}'::jsonb,
    mode           varchar(12) not null default 'DRY_RUN',
    status         varchar(24) not null default 'PARSING',
    stats          jsonb not null default '{}'::jsonb,
    items_preview  jsonb, -- 解析产物（确认前的全量预览，worker 写入）
    locked_by      varchar(64) not null default '',
    run_after      timestamptz not null default now(),
    created_by     uuid references users(id),
    created_at     timestamptz not null default now(),
    updated_at     timestamptz not null default now(),
    constraint ck_case_import_source check (source in ('MARKDOWN','MEEGLE','QCINFRA')),
    constraint ck_case_import_mode check (mode in ('DRY_RUN','COMMIT')),
    constraint ck_case_import_status check (status in
        ('PARSING','PREVIEW','IMPORTING','AWAITING_RESOLUTION','DONE','FAILED','CANCELLED'))
);
create index if not exists idx_case_import_batches_status on case_import_batches (status, run_after);

create table if not exists case_import_items (
    id                uuid primary key default gen_random_uuid(),
    batch_id          uuid not null references case_import_batches(id) on delete cascade,
    idx               integer not null,
    external_id       varchar(200) not null default '',
    parsed            jsonb not null,
    base_case_version bigint,
    result            varchar(16) not null default 'CREATED',
    warnings          jsonb not null default '[]'::jsonb,
    case_id           uuid,
    constraint ck_case_import_result check (result in
        ('CREATED','UPDATED','SKIPPED','FAILED','PENDING_FIX','CONFLICT')),
    constraint uq_case_import_items unique (batch_id, idx)
);

create table if not exists case_mcp_requests (
    id           uuid primary key default gen_random_uuid(),
    request_id   varchar(128) not null,
    caller       jsonb not null default '{}'::jsonb,
    target       jsonb not null default '{}'::jsonb,
    base_version bigint,
    status       varchar(20) not null default 'PENDING',
    result       jsonb,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    constraint ck_case_mcp_status check (status in ('PENDING','DONE','PROPOSAL_PENDING','FAILED','CONFLICT')),
    constraint uq_case_mcp_request unique (request_id)
);

create table if not exists case_export_tasks (
    id          uuid primary key default gen_random_uuid(),
    set_id      uuid not null references case_sets(id) on delete cascade,
    set_version bigint,
    scope       varchar(12) not null default 'PUBLISHED',
    format      varchar(8) not null,
    range_spec  jsonb not null default '{}'::jsonb,
    status      varchar(12) not null default 'QUEUED',
    object_key  varchar(300) not null default '',
    error       varchar(500) not null default '',
    locked_by   varchar(64) not null default '',
    run_after   timestamptz not null default now(),
    created_by  uuid references users(id),
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    constraint ck_case_export_scope check (scope in ('PUBLISHED','WORKING')),
    constraint ck_case_export_format check (format in ('MD','XLSX','XMIND')),
    constraint ck_case_export_status check (status in ('QUEUED','RUNNING','DONE','FAILED','CANCELLED'))
);

-- ============ 上下文同步（批次三启用，批次一仅落表、开关默认关） ============

create table if not exists case_context_sync_states (
    case_id          uuid primary key,
    set_id           uuid not null,
    engine_object_id varchar(200) not null default '',
    synced_version   bigint,
    state            varchar(16) not null default 'UNSYNCED',
    retry_count      integer not null default 0,
    last_success_at  timestamptz,
    last_error       varchar(500) not null default '',
    updated_at       timestamptz not null default now(),
    constraint ck_case_sync_state check (state in
        ('UNSYNCED','QUEUED','PROCESSING','SEARCHABLE','STALE','FAILED','DELETE_QUEUED','DELETED'))
);

create table if not exists case_sync_tasks (
    id              uuid primary key default gen_random_uuid(),
    case_id         uuid not null,
    task_type       varchar(16) not null,
    payload_version bigint,
    status          varchar(12) not null default 'QUEUED',
    locked_by       varchar(64) not null default '',
    run_after       timestamptz not null default now(),
    created_at      timestamptz not null default now(),
    constraint ck_case_sync_task_type check (task_type in ('UPSERT','DELETE','ACL_UPDATE'))
);
create index if not exists idx_case_sync_tasks_status on case_sync_tasks (status, run_after);

-- ============ 绑定与迁移记录 ============

create table if not exists case_meegle_bindings (
    case_id        uuid not null references cases(id) on delete cascade,
    meegle_set_id  bigint not null,
    meegle_node_id varchar(64) not null,
    created_at     timestamptz not null default now(),
    primary key (case_id, meegle_set_id, meegle_node_id)
);

create table if not exists case_hash_migration_log (
    id                           uuid primary key default gen_random_uuid(),
    hash_version                 integer not null,
    case_id                      uuid not null,
    backup_approved_case_version bigint,
    backup_approved_content_hash varchar(64) not null default '',
    backup_approved_hash_version integer,
    migrated_at                  timestamptz not null default now()
);
create index if not exists idx_case_hash_migration_case on case_hash_migration_log (case_id, hash_version);
