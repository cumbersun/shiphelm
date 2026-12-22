-- ============================================================================================
-- 用例管理平台 · 数据库发布 SQL（最终版，单文件）
-- 生成自代码版本 1374d3bbb（分支 feature/20261020-case-management，2026-11-20）
-- ============================================================================================
-- 作用：把用例管理平台需要的全部数据库变更一次执行完——31 张 case 表、case_sets 的 md 真源列与约束（格式含纯文档 plain）、
--       10 枚 CASE_* 权限键、4 条 AGENT_CASE_* 路由目录行、12 条用例域审计规则。
-- 来源：apps/backend/sql/migrations/20261021_case_management_foundation.sql
--       apps/backend/sql/migrations/20261030_case_management_markdown_sets.sql
--       apps/backend/sql/migrations/20261030_case_management_markdown_drafts.sql
--       apps/backend/sql/migrations/20261030_case_management_markdown_ops.sql
--       apps/backend/sql/migrations/20261120_case_management_markdown_plain.sql
--       apps/backend/sql/seeds/configure_case_management_permissions.sql
--       apps/backend/sql/seeds/configure_agent_mcp_permissions_and_audit.sql（AGENT_CASE_* 四行）
--       以上文件仍是唯一事实源；本文件只做顺序拼装与前后校验，不改写任何建表 / 种子语句。
--
-- 幂等：所有语句都是 if not exists / where not exists / update-or-insert，可以重复执行；
--       已经建过表只缺种子的库（例如共享测试库）直接整文件重跑即可，只会补齐缺的部分。
-- 事务：审核平台（Archery 上线工单）逐条执行、逐条提交，不保证整体回滚——所有语句幂等，任一条失败时修正原因后把整份文件重新提交即可；
--       用 psql 执行时加 --single-transaction，由 psql 整体包一个事务，失败整体回滚。
-- 前置：PostgreSQL ≥ 13（gen_random_uuid）；库里已有平台表 users、spaces、business、storage_objects、
--       permission_items、permission_group_items、audit_rules（由第 1 段检查）。
-- 执行：① 审核平台：本文件作为上线工单提交（只含 DDL / DML，已按平台规则去掉删表语句、查询语句与 psql 元命令）；
--          执行完在「SQL 查询」里运行同目录 case-management-verify.sql 核对结果（单条 SELECT、不含 *，兼容「禁止查询 *」）。
--       ② psql：psql "$DSN" -v ON_ERROR_STOP=1 --single-transaction -f case-management-release.sql
--          之后 psql "$DSN" -f case-management-verify.sql
-- 期望：第 1 段前置检查、第 7 段结果校验都不报错；核对查询显示 case 表 31、CASE 权限键 10、AGENT_CASE 目录行 4、审计规则不少于 12。
--
-- 本文件不包含、需要另行处理的事项：
--   1. Nacos：Auth.PermissionEnforcedPrefixes 增加 /api/case 与 /api/agent/case；CaseWorkers.* 开关（技术方案 §17 步 1、步 7）。
--   2. 把 CASE_* 权限键分配给哪些权限组是业务决定，本文件不授予；文末「附 1」是注释掉的授予模板。
--   3. 执行账号不是后端运行账号时（审核平台用的是平台里配置的实例账号，常常是 DBA 账号），新表归执行账号所有，后端没有读写权限：
--      执行成功后按文末「附 2」把占位符换成生产后端实际账号，作为第二张上线工单提交。
--      用后端账号直接执行（共享测试库即如此），或库里已为后端配置了默认授权时，不需要这一步。
--   4. 应用部署顺序：本文件 → backend → agent-mcp → frontend（技术方案 §17 步 4～6）。
--
-- DBA 审核提示：
--   · 第 2 段首行 create extension if not exists "pgcrypto"：已安装时直接跳过；master 上已上线的多份迁移（如
--     20260930_resource_pool_foundation.sql）同样执行过这一句，生产库应已安装。未安装时需要对本库有 CREATE 权限（PG13 起是可信扩展）。
--     表主键用的 gen_random_uuid() 在 PG13+ 内置，这一行只是兼容旧版本的保险。
--   · 原 migration（20261030_case_management_markdown_sets.sql）开头有两条清理早期草案表 case_docs / case_doc_versions 的删表语句，
--     本文件省略：这两张表只在测试库建过、生产不存在，审核平台也禁止提交删表语句。
--   · 新建的都是空表和空表上的索引，不涉及已有大表的 DDL，不需要 CONCURRENTLY；种子只增改
--     permission_items / permission_group_items / audit_rules 的少量行。
--   · 第 3 段（续）把 case_sets.markdown_format 的检查约束先删后加、放进 plain：首次执行时表是空的；
--     已经执行过旧版本文件的库整份重跑即可，只有这一处会变。
--   · 迁移只前滚、不带回滚段（技术方案 §17 步 2）。上线前请按惯例做库快照。
-- ============================================================================================

-- ============================================================================================
-- 第 1 段 · 前置检查（只读；缺前置表直接报错退出）
-- ============================================================================================
DO $$
DECLARE missing text; conflicts text;
BEGIN
    SELECT string_agg(name, ', ' ORDER BY name) INTO missing
    FROM unnest(ARRAY['users','spaces','business','storage_objects','permission_items','permission_group_items','audit_rules']) AS name
    WHERE to_regclass('public.' || name) IS NULL;
    IF missing IS NOT NULL THEN
        RAISE EXCEPTION '缺少平台前置表：%。请先确认连的是 Codrive 业务库再执行。', missing;
    END IF;
    IF current_setting('server_version_num')::int < 130000 THEN
        RAISE EXCEPTION 'PostgreSQL 版本过低（%），需要 13 以上', current_setting('server_version');
    END IF;
    -- 建表语句不带 schema 前缀，落在当前 schema；审核平台逐条提交且禁止删表，建错 schema 很难清理，这里先拦住
    IF current_schema() IS DISTINCT FROM 'public' THEN
        RAISE EXCEPTION '当前 schema 是 %，本文件必须在 public 下执行（请检查执行账号的 search_path）', current_schema();
    END IF;
    -- 权限项的 item_key 与 (api_path, http_method) 都是全表唯一（含已软删的行）：本次要写入的键或路径若已被别的键占用、
    -- 或同名键只剩软删行，后面插入会撞唯一索引。这里提前报出具体冲突，交人工确认后再执行。
    SELECT string_agg(format('%s %s 已被 %s 占用', d.http_method, d.api_path, p.item_key), '；' ORDER BY d.api_path, d.http_method)
      INTO conflicts
    FROM (VALUES
        ('AGENT_CASE_FIELD_RULE_LIST','/api/agent/case-field-rules','GET'),
        ('AGENT_CASE_SET_GET','/api/agent/case-sets/*','GET'),
        ('AGENT_CASE_SET_GET','/api/agent/case-sets/:id','GET'),
        ('AGENT_CASE_SET_SAVE','/api/agent/case-sets/save','POST'),
        ('AGENT_CASE_WRITE_REQUEST_GET','/api/agent/case-write-requests/*','GET'),
        ('AGENT_CASE_WRITE_REQUEST_GET','/api/agent/case-write-requests/:requestId','GET'),
        ('CASE_BASELINE_MANAGE','/api/case-sets/:id/archive','POST'),
        ('CASE_CONFIG','/api/case-tags','POST'),
        ('CASE_EDIT','/api/case-sets','POST'),
        ('CASE_IMPORT','/api/case-imports','POST'),
        ('CASE_PROPOSAL_DECIDE','/api/case-proposals/:id/accept','POST'),
        ('CASE_REVIEW_CLOSE','/api/case-reviews/:id/close','POST'),
        ('CASE_REVIEW_INITIATE','/api/case-reviews','POST'),
        ('CASE_REVIEW_PARTICIPATE','/api/case-reviews/:id/comments','POST'),
        ('CASE_TRANSFER','/api/case-converts/commit','POST'),
        ('CASE_VIEW','/api/case-sets','GET')
    ) AS d(item_key, api_path, http_method)
    JOIN public.permission_items p ON p.api_path = d.api_path AND p.http_method = d.http_method AND p.item_key <> d.item_key;
    IF conflicts IS NOT NULL THEN
        RAISE EXCEPTION '权限项路径冲突：%', conflicts;
    END IF;
    SELECT string_agg(p.item_key, ', ' ORDER BY p.item_key) INTO conflicts
    FROM public.permission_items p
    WHERE p.deleted_at IS NOT NULL
      AND p.item_key IN ('CASE_VIEW','CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE','CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG','AGENT_CASE_SET_SAVE','AGENT_CASE_SET_GET','AGENT_CASE_WRITE_REQUEST_GET','AGENT_CASE_FIELD_RULE_LIST')
      AND NOT EXISTS (SELECT 1 FROM public.permission_items q WHERE q.item_key = p.item_key AND q.deleted_at IS NULL);
    IF conflicts IS NOT NULL THEN
        RAISE EXCEPTION '以下权限键只剩软删行，直接插入会撞唯一索引，请先确认是否恢复：%', conflicts;
    END IF;
    RAISE NOTICE '前置检查通过：当前库 %，PostgreSQL %', current_database(), current_setting('server_version');
END $$;

-- ============================================================================================
-- 第 2 段 · 批次一建表（29 张）
-- 来源：sql/migrations/20261021_case_management_foundation.sql（原文照搬）
-- ============================================================================================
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

-- ============================================================================================
-- 第 3 段 · md 真源并入用例集
-- 来源：sql/migrations/20261030_case_management_markdown_sets.sql（原文照搬，去掉了文件自带的 begin/commit 与两条清理早期草案表的删表语句：生产不存在这两张表，审核平台也禁止删表）
-- ============================================================================================
-- 用例管理：md 真源并入用例集（技术方案 §21，2026-10-30）。
-- 一份 md 文档 = 一个用例集：集合头记 doc_key / 方言 / 当前 md 版本号，正文按版本 append-only 存于
-- case_set_markdown_versions（content 列即真源，storage_object_id 指向可选对象存储镜像登记）。
-- 早期草案的独立文档表（case_docs / case_doc_versions，仅测试库建过）一并撤销。
alter table case_sets
    add column if not exists doc_key          varchar(200),
    add column if not exists markdown_format  varchar(16),
    add column if not exists markdown_version bigint not null default 0;

-- doc_key 是推送脚本的稳定标识（含软删行，避免删后重推撞出第二个集合）。
create unique index if not exists uq_case_sets_doc_key
    on case_sets (doc_key) where doc_key is not null;

do $$
begin
    if not exists (select 1 from pg_constraint where conname = 'ck_case_sets_markdown_format') then
        alter table case_sets add constraint ck_case_sets_markdown_format
            check (markdown_format is null or markdown_format in ('case_design', 'aacw', 'seven_level'));
    end if;
end $$;

create table if not exists case_set_markdown_versions (
    id                uuid primary key default gen_random_uuid(),
    set_id            uuid not null references case_sets(id) on delete cascade,
    version           bigint not null,
    content           text not null,
    content_sha256    char(64) not null,
    case_count        integer not null default 0,
    source            varchar(16) not null default 'import',
    storage_object_id uuid references storage_objects(id),
    operator          varchar(200) not null default '',
    created_by        uuid references users(id),
    created_at        timestamptz not null default now(),
    constraint uq_case_set_markdown_versions unique (set_id, version),
    constraint ck_case_set_markdown_versions_version check (version >= 1),
    constraint ck_case_set_markdown_versions_source check (source in ('import', 'upload', 'edit', 'rollback'))
);

-- ============================================================================================
-- 第 3 段（续）· md 集合新增纯文档格式 plain
-- 来源：sql/migrations/20261120_case_management_markdown_plain.sql（原文照搬，去掉了文件自带的 begin/commit）
-- ============================================================================================
-- 用例管理：md 集合新增「纯文档」格式 plain（2026-11-20）。
-- 导入 / 推送的正文认不出用例格式时按纯文档保存：原文照存、版本照记、用例数 0，页面按 md 文档展示。
-- 只放宽 case_sets.markdown_format 的取值检查，可重复执行。
alter table case_sets drop constraint if exists ck_case_sets_markdown_format;
alter table case_sets add constraint ck_case_sets_markdown_format
    check (markdown_format is null or markdown_format in ('case_design', 'aacw', 'seven_level', 'plain'));

-- ============================================================================================
-- 第 4 段 · md 脑图编辑草稿与版本操作记录
-- 来源：sql/migrations/20261030_case_management_markdown_drafts.sql（原文照搬，去掉了文件自带的 begin/commit）
-- ============================================================================================
-- 用例管理：md 真源集合的脑图编辑草稿（技术方案 §21.5，2026-10-30）。
-- 草稿 = 未保存的 ops 队列（按人），不进版本链；保存/全文替换时删掉本人草稿；基于旧版本的草稿读取时丢弃。
create table if not exists case_set_markdown_drafts (
    id           uuid primary key default gen_random_uuid(),
    set_id       uuid not null references case_sets(id) on delete cascade,
    user_id      uuid not null references users(id) on delete cascade,
    base_version bigint not null,
    ops          jsonb not null default '[]'::jsonb,
    temp_kinds   jsonb not null default '[]'::jsonb,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    constraint uq_case_set_markdown_drafts unique (set_id, user_id)
);
-- 用例管理：md 真源集合的脑图编辑与版本管理（技术方案 §21.5，2026-10-30）。
-- 版本行记录本次结构化操作（审计/回放）；回滚也是追加版本（source=rollback）。
alter table case_set_markdown_versions add column if not exists ops_json jsonb;

-- ============================================================================================
-- 第 5 段 · 权限键、EDIT ⊃ VIEW 补齐、审计规则
-- 来源：sql/seeds/configure_case_management_permissions.sql（原文照搬）
-- ============================================================================================
-- 用例管理平台权限种子（技术方案 §4.1，幂等可重放）。
-- 能力键 10 枚：键之间无蕴含关系；本脚本结尾强制「写类键权限组必含 CASE_VIEW」（第十轮附加 2）。
-- AGENT_CASE_* 行仅作路由目录记录：运行时授权经 agentmcp 映射到平台能力键，禁止独立授权。

WITH desired_permissions (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
        ('CASE_VIEW',               '用例查看',       '/api/case-sets',                    'GET',  'case', 'read',  '查看集合/用例/脑图/版本/评审记录、复制链接'),
        ('CASE_EDIT',               '用例编辑',       '/api/case-sets',                    'POST', 'case', 'write', '创建/编辑/提交/发布/回滚/删除恢复/废弃启用/转化副本/结构变更'),
        ('CASE_IMPORT',             '用例导入',       '/api/case-imports',                 'POST', 'case', 'write', '导入批次建/确认/撤销'),
        ('CASE_REVIEW_INITIATE',    '评审发起',       '/api/case-reviews',                 'POST', 'case', 'write', '发起/撤回评审'),
        ('CASE_REVIEW_PARTICIPATE', '评审参与',       '/api/case-reviews/:id/comments',    'POST', 'case', 'write', '评论、打标、标记已修改、本人标记完成'),
        ('CASE_REVIEW_CLOSE',       '评审收尾',       '/api/case-reviews/:id/close',       'POST', 'case', 'write', '通过/关闭/收尾裁决/参与人管理与豁免（对象级条件另判）'),
        ('CASE_BASELINE_MANAGE',    '基线管理',       '/api/case-sets/:id/archive',        'POST', 'case', 'write', '沉淀/对比更新/发布基线'),
        ('CASE_TRANSFER',           '用例迁移',       '/api/case-converts/commit',         'POST', 'case', 'write', '迁移归属/跨业务线转化（双侧授权）'),
        ('CASE_PROPOSAL_DECIDE',    '提案裁决',       '/api/case-proposals/:id/accept',    'POST', 'case', 'write', '接受/拒绝/撤销提案条目'),
        ('CASE_CONFIG',             '用例配置',       '/api/case-tags',                    'POST', 'case', 'write', '标签/自定义字段/字典/业务线设置/待审标签治理')
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT d.item_key, d.name, d.api_path, d.http_method, d.resource_type, d.operation_type, d.description
FROM desired_permissions d
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = d.item_key AND pi.deleted_at IS NULL
);

-- Agent 路由目录行（AGENT_* 不得获得独立权限组授权；见 configure_agent_mcp_permissions_and_audit.sql 的清理块）。
WITH desired_agent (item_key, name, api_path, http_method, resource_type, operation_type, description) AS (
    VALUES
        ('AGENT_CASE_SET_SAVE',          'Agent 用例写入',   '/api/agent/case-sets/save',           'POST', 'case', 'write', 'codrive.case_set.save → CASE_EDIT'),
        ('AGENT_CASE_SET_GET',           'Agent 用例读取',   '/api/agent/case-sets/:id',            'GET',  'case', 'read',  'codrive.case_set.get → CASE_VIEW'),
        ('AGENT_CASE_WRITE_REQUEST_GET', 'Agent 写请求查询', '/api/agent/case-write-requests/:requestId', 'GET', 'case', 'read', 'codrive.case_write_request.get → CASE_VIEW（本人请求）'),
        ('AGENT_CASE_FIELD_RULE_LIST',   'Agent 字段规则',   '/api/agent/case-field-rules',         'GET',  'case', 'read',  'codrive.case_field_rule.list → CASE_VIEW')
)
INSERT INTO public.permission_items
    (item_key, name, api_path, http_method, resource_type, operation_type, description)
SELECT d.item_key, d.name, d.api_path, d.http_method, d.resource_type, d.operation_type, d.description
FROM desired_agent d
WHERE NOT EXISTS (
    SELECT 1 FROM public.permission_items pi
    WHERE pi.item_key = d.item_key AND pi.deleted_at IS NULL
);

-- EDIT⊃VIEW 校验与补齐：任何持写类键的权限组自动补授 CASE_VIEW。
-- /internal/v1/case-health 持续校验该不变式（§19-9）。
INSERT INTO public.permission_group_items (group_id, permission_item_id)
SELECT DISTINCT pgi.group_id,
       (SELECT id FROM public.permission_items WHERE item_key = 'CASE_VIEW' AND deleted_at IS NULL LIMIT 1)
FROM public.permission_group_items pgi
JOIN public.permission_items pi ON pi.id = pgi.permission_item_id AND pi.deleted_at IS NULL
WHERE pgi.deleted_at IS NULL
  AND pi.item_key IN ('CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE',
                      'CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG')
  AND NOT EXISTS (
      SELECT 1 FROM public.permission_group_items pgi2
      JOIN public.permission_items pi2 ON pi2.id = pgi2.permission_item_id AND pi2.deleted_at IS NULL
      WHERE pgi2.deleted_at IS NULL
        AND pgi2.group_id = pgi.group_id
        AND pi2.item_key = 'CASE_VIEW'
  );

-- 审计规则：用例域写路由走通用异步审计（combinedMw 内 auditMw），登记展示元数据。
INSERT INTO public.audit_rules
    (method, path_pattern, enabled, resource_type, action_type, description, priority, field_extractors, display_fields, prev_state_config)
SELECT v.method, v.path_pattern, true, 'CASE', v.action_type, v.description, 100,
       '[]'::jsonb, '[]'::jsonb, '{}'::jsonb
FROM (VALUES
    ('POST',   '/api/case-sets',                     'CASE_SET_CREATE',    '创建用例集'),
    ('PATCH',  '/api/case-sets/:id',                 'CASE_SET_UPDATE',    '更新用例集'),
    ('DELETE', '/api/case-sets/:id',                 'CASE_SET_DELETE',    '删除用例集'),
    ('POST',   '/api/case-sets/:id/publish',         'CASE_SET_PUBLISH',   '发布用例集'),
    ('POST',   '/api/case-sets/:id/draft/commit',    'CASE_DRAFT_COMMIT',  '提交用例变更'),
    ('POST',   '/api/case-sets/:id/unblock',         'CASE_SET_UNBLOCK',   '管理员清除互斥占用'),
    ('POST',   '/api/case-imports',                  'CASE_IMPORT_CREATE', '创建导入批次'),
    ('POST',   '/api/case-imports/:id/confirm',      'CASE_IMPORT_CONFIRM','确认导入'),
    ('POST',   '/api/case-imports/:id/revert',       'CASE_IMPORT_REVERT', '撤销导入'),
    ('POST',   '/api/case-converts/commit',          'CASE_CONVERT_COMMIT','用例转化/迁移'),
    ('POST',   '/api/case-proposals/:id/accept',     'CASE_PROPOSAL_ACCEPT','接受变更提案'),
    ('POST',   '/api/case-proposals/:id/reject',     'CASE_PROPOSAL_REJECT','拒绝变更提案')
) AS v(method, path_pattern, action_type, description)
WHERE NOT EXISTS (
    SELECT 1 FROM public.audit_rules ar
    WHERE ar.method = v.method AND ar.path_pattern = v.path_pattern
);

-- ============================================================================================
-- 第 6 段 · AGENT_CASE_* 路由目录行（与 configure_agent_mcp_permissions_and_audit.sql 同一写法）
-- ============================================================================================
-- 第 5 段的种子若在空库上先插入了 :id 风格的路径，这里统一改成 agent 种子使用的 /* 风格与大写资源类型；
-- 已是该格式的库这段是空更新。AGENT_* 行只做路由目录记录，运行时授权经 agentmcp 映射到 CASE_VIEW / CASE_EDIT，不得独立授权。
WITH desired(item_key,name,api_path,http_method,resource_type,operation_type,description) AS (VALUES
('AGENT_CASE_SET_SAVE','Agent 写入用例集','/api/agent/case-sets/save','POST','CASE','WRITE','新建集合直写、已有集合转变更提案；授权映射平台键 CASE_EDIT'),
('AGENT_CASE_SET_GET','Agent 读取用例集','/api/agent/case-sets/*','GET','CASE','READ','已发布 / working 视图读取；授权映射平台键 CASE_VIEW'),
('AGENT_CASE_WRITE_REQUEST_GET','Agent 查询用例写入请求','/api/agent/case-write-requests/*','GET','CASE','READ','按 request_id 回查写入结果；授权映射平台键 CASE_VIEW'),
('AGENT_CASE_FIELD_RULE_LIST','Agent 查询用例字段规则','/api/agent/case-field-rules','GET','CASE','READ','按业务线下发字段规则与模板；授权映射平台键 CASE_VIEW')
),updated AS (
 UPDATE public.permission_items p SET name=d.name,api_path=d.api_path,http_method=d.http_method,resource_type=d.resource_type,operation_type=d.operation_type,description=d.description,deleted_at=NULL,updated_at=now()
 FROM desired d WHERE p.item_key=d.item_key RETURNING p.item_key
)
INSERT INTO public.permission_items(item_key,name,api_path,http_method,resource_type,operation_type,description)
SELECT d.* FROM desired d WHERE NOT EXISTS(SELECT 1 FROM updated u WHERE u.item_key=d.item_key);

-- ============================================================================================
-- 第 7 段 · 结果校验（任一项不满足即报错；psql --single-transaction 下整体回滚，审核平台下前面语句已提交、修正后整份重提即可）
-- ============================================================================================
DO $$
DECLARE missing text; n int;
BEGIN
    SELECT string_agg(name, ', ' ORDER BY name) INTO missing
    FROM unnest(ARRAY['case_tags','case_field_defs','case_business_settings','case_modules','case_sets','case_groups','cases','case_tag_bindings','case_versions','case_commits','case_commit_cases','case_set_versions','case_set_structure_log','case_drafts','case_change_proposals','case_proposal_items','case_reviews','case_review_scope_items','case_review_participants','case_review_marks','case_review_comments','case_import_batches','case_import_items','case_mcp_requests','case_export_tasks','case_context_sync_states','case_sync_tasks','case_meegle_bindings','case_hash_migration_log','case_set_markdown_versions','case_set_markdown_drafts']) AS name
    WHERE to_regclass('public.' || name) IS NULL;
    IF missing IS NOT NULL THEN RAISE EXCEPTION '用例管理表缺失：%', missing; END IF;

    SELECT count(*) INTO n FROM information_schema.columns
    WHERE table_schema='public' AND table_name='case_sets' AND column_name IN ('doc_key','markdown_format','markdown_version');
    IF n <> 3 THEN RAISE EXCEPTION 'case_sets 缺少 md 真源列（期望 3 列，实际 %）', n; END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_case_sets_markdown_format') THEN
        RAISE EXCEPTION '缺少约束 ck_case_sets_markdown_format';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'ck_case_sets_markdown_format' AND pg_get_constraintdef(oid) LIKE '%''plain''%') THEN
        RAISE EXCEPTION '约束 ck_case_sets_markdown_format 未放进纯文档格式 plain';
    END IF;
    IF NOT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='case_set_markdown_versions' AND column_name='ops_json') THEN
        RAISE EXCEPTION 'case_set_markdown_versions 缺少 ops_json 列';
    END IF;

    SELECT count(*) INTO n FROM public.permission_items WHERE deleted_at IS NULL AND item_key IN ('CASE_VIEW','CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE','CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG');
    IF n <> 10 THEN RAISE EXCEPTION 'CASE_* 权限键期望 10 枚，实际 %', n; END IF;
    SELECT count(*) INTO n FROM public.permission_items WHERE deleted_at IS NULL AND item_key IN ('AGENT_CASE_SET_SAVE','AGENT_CASE_SET_GET','AGENT_CASE_WRITE_REQUEST_GET','AGENT_CASE_FIELD_RULE_LIST');
    IF n <> 4 THEN RAISE EXCEPTION 'AGENT_CASE_* 目录行期望 4 条，实际 %', n; END IF;
    SELECT count(*) INTO n FROM public.audit_rules WHERE resource_type = 'CASE' AND path_pattern LIKE '/api/case%';
    IF n < 12 THEN RAISE EXCEPTION '用例域审计规则期望至少 12 条，实际 %', n; END IF;

    IF EXISTS (
        SELECT 1 FROM public.permission_group_items pgi
        JOIN public.permission_items pi ON pi.id = pgi.permission_item_id AND pi.deleted_at IS NULL
        WHERE pgi.deleted_at IS NULL AND pi.item_key IN ('CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE','CASE_REVIEW_CLOSE','CASE_BASELINE_MANAGE','CASE_TRANSFER','CASE_PROPOSAL_DECIDE','CASE_CONFIG')
          AND NOT EXISTS (
              SELECT 1 FROM public.permission_group_items pgi2
              JOIN public.permission_items pi2 ON pi2.id = pgi2.permission_item_id AND pi2.deleted_at IS NULL
              WHERE pgi2.deleted_at IS NULL AND pgi2.group_id = pgi.group_id AND pi2.item_key = 'CASE_VIEW')
    ) THEN RAISE EXCEPTION '存在持写类 CASE 键但没有 CASE_VIEW 的权限组，违反 EDIT ⊃ VIEW 不变式'; END IF;

    RAISE NOTICE '用例管理发布 SQL 校验通过';
END $$;

-- ============================================================================================
-- 附录 · 执行后按需处理（以下全是注释，提交到审核平台不会被执行）
-- ============================================================================================
-- --------------------------------------------------------------------------------------------
-- 附 1：权限组授予模板（默认注释掉；由业务决定哪些权限组拿哪些键后，替换 <权限组 group_key> 执行）。
-- 写类键必须和 CASE_VIEW 一起授予，否则第 7 段校验会拦下。
-- --------------------------------------------------------------------------------------------
-- INSERT INTO public.permission_group_items (group_id, permission_item_id)
-- SELECT g.id, pi.id
-- FROM public.permission_groups g
-- JOIN public.permission_items pi ON pi.deleted_at IS NULL
--  AND pi.item_key IN ('CASE_VIEW','CASE_EDIT','CASE_IMPORT','CASE_REVIEW_INITIATE','CASE_REVIEW_PARTICIPATE','CASE_REVIEW_CLOSE')
-- WHERE g.group_key = '<权限组 group_key>' AND g.deleted_at IS NULL
-- ON CONFLICT (group_id, permission_item_id) DO NOTHING;

-- --------------------------------------------------------------------------------------------
-- 附 2：后端运行账号授权模板（默认注释掉）。
-- 只在由 DBA Role 执行本文件时需要：把 <BACKEND_RUNTIME_ROLE> 换成生产后端实际使用的数据库账号后执行。
-- 不得把占位符原样复制到生产执行。表全部用 UUID 主键，没有序列，不需要额外授序列权限。
-- --------------------------------------------------------------------------------------------
-- GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE
--     public.case_tags,
--     public.case_field_defs,
--     public.case_business_settings,
--     public.case_modules,
--     public.case_sets,
--     public.case_groups,
--     public.cases,
--     public.case_tag_bindings,
--     public.case_versions,
--     public.case_commits,
--     public.case_commit_cases,
--     public.case_set_versions,
--     public.case_set_structure_log,
--     public.case_drafts,
--     public.case_change_proposals,
--     public.case_proposal_items,
--     public.case_reviews,
--     public.case_review_scope_items,
--     public.case_review_participants,
--     public.case_review_marks,
--     public.case_review_comments,
--     public.case_import_batches,
--     public.case_import_items,
--     public.case_mcp_requests,
--     public.case_export_tasks,
--     public.case_context_sync_states,
--     public.case_sync_tasks,
--     public.case_meegle_bindings,
--     public.case_hash_migration_log,
--     public.case_set_markdown_versions,
--     public.case_set_markdown_drafts
-- TO <BACKEND_RUNTIME_ROLE>;
