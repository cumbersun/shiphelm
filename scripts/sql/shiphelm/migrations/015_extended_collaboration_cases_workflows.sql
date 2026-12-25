-- ShipHelm v0.1 extended business modules baseline (015):
-- Bugs & progress, Missions & work-item acceptance reports, Iterations, Feedback Center,
-- Agents/Prompts/Skills extensions & MCP statistics, Workflows & execution runtime,
-- Query Views/Navigation/Workbench, Knowledge Bases, Requirement Node Members,
-- Multica integration, Task urges/progress, Collaboration assessment, Resource Pool,
-- Vibe Share, and Case Management (29 tables).
--
-- Strictly excludes Group-A removed modules (competitor_monitor_*, cosignal_*),
-- optional apps/console tables (console_*), and disabled Group-B enterprise tables
-- (lark_*, *_abee_*, product_acceptance_*, requirement_translation_orders,
-- nimbus_release_orders, knowledge_source_mappings).
-- Idempotent and single-transaction compatible with scripts/sql/shiphelm/migrate.py.

-- ===========================================================================
-- 1. Core GO-ONLY secondary tables & sequences
-- ===========================================================================

CREATE SEQUENCE IF NOT EXISTS public.bug_seq START WITH 1 INCREMENT BY 1;
CREATE SEQUENCE IF NOT EXISTS public.mission_no_seq START WITH 1 INCREMENT BY 1;

CREATE TABLE IF NOT EXISTS public.bugs (
    id                  uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    bug_no              varchar(64)  NOT NULL,
    bug_seq             bigint       NOT NULL DEFAULT nextval('public.bug_seq'),
    title               varchar(512) NOT NULL,
    description         text         NOT NULL DEFAULT '',
    severity            varchar(32)  NOT NULL DEFAULT 'NORMAL',
    bug_type            varchar(64)  NOT NULL DEFAULT 'FUNCTIONAL',
    client_type         varchar(64)  NOT NULL DEFAULT '',
    discovery_method    varchar(64)  NOT NULL DEFAULT '',
    discovery_phase     varchar(64)  NOT NULL DEFAULT '',
    reproducible        varchar(32)  NOT NULL DEFAULT '',
    auto_source         varchar(64)  NOT NULL DEFAULT '',
    expected_result     text         NOT NULL DEFAULT '',
    actual_result       text         NOT NULL DEFAULT '',
    status              varchar(32)  NOT NULL DEFAULT 'NEW',
    resolution          varchar(64),
    requirement_id      uuid         REFERENCES public.requirements (id),
    project_id          uuid         REFERENCES public.projects (id),
    space_id            uuid         REFERENCES public.spaces (id),
    primary_business_id uuid         NOT NULL REFERENCES public.business (id),
    watchers            jsonb        NOT NULL DEFAULT '[]'::jsonb,
    discoverer_id       uuid         REFERENCES public.users (id),
    assignee_user_id    uuid         REFERENCES public.users (id),
    created_by          uuid         REFERENCES public.users (id),
    updated_by          uuid         REFERENCES public.users (id),
    resolved_at         timestamptz,
    closed_at           timestamptz,
    created_at          timestamptz  NOT NULL DEFAULT now(),
    updated_at          timestamptz  NOT NULL DEFAULT now(),
    deleted_at          timestamptz,
    iteration_id        uuid,
    note                text,
    retrospective       jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_bugs_bug_no_active
    ON public.bugs (bug_no)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_space_id
    ON public.bugs (space_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_primary_business_id
    ON public.bugs (primary_business_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_requirement_id
    ON public.bugs (requirement_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_project_id
    ON public.bugs (project_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_assignee_status
    ON public.bugs (assignee_user_id, status)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_bugs_iteration_id
    ON public.bugs (iteration_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.bug_work_items (
    bug_id       uuid NOT NULL REFERENCES public.bugs (id) ON DELETE CASCADE,
    work_item_id uuid NOT NULL REFERENCES public.work_items (id) ON DELETE CASCADE,
    PRIMARY KEY (bug_id, work_item_id)
);

CREATE INDEX IF NOT EXISTS idx_bug_work_items_work_item_id
    ON public.bug_work_items (work_item_id);

CREATE TABLE IF NOT EXISTS public.missions (
    id               uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id         uuid         NOT NULL REFERENCES public.spaces (id),
    mission_no       varchar(64)  NOT NULL,
    task_type        varchar(32)  NOT NULL DEFAULT 'normal',
    title            varchar(512) NOT NULL,
    description      text         NOT NULL DEFAULT '',
    priority         varchar(32)  NOT NULL DEFAULT 'P2',
    status           varchar(32)  NOT NULL DEFAULT 'todo',
    iteration_id     uuid,
    estimate_days    numeric(10,2),
    planned_start_at timestamptz,
    planned_end_at   timestamptz,
    started_at       timestamptz,
    completed_at     timestamptz,
    extra            jsonb        NOT NULL DEFAULT '{}'::jsonb,
    created_by       uuid         REFERENCES public.users (id),
    updated_by       uuid         REFERENCES public.users (id),
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    deleted_at       timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_missions_mission_no_active
    ON public.missions (mission_no)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_missions_space_status
    ON public.missions (space_id, status)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_missions_iteration_id
    ON public.missions (iteration_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.mission_business (
    mission_id    uuid        NOT NULL REFERENCES public.missions (id) ON DELETE CASCADE,
    business_id   uuid        NOT NULL REFERENCES public.business (id),
    business_type varchar(32) NOT NULL DEFAULT 'LEAD',
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz,
    PRIMARY KEY (mission_id, business_id)
);

CREATE INDEX IF NOT EXISTS idx_mission_business_business_id
    ON public.mission_business (business_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.mission_members (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    mission_id  uuid        NOT NULL REFERENCES public.missions (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES public.users (id),
    member_type varchar(32) NOT NULL DEFAULT 'ASSIGNEE',
    joined_at   timestamptz NOT NULL DEFAULT now(),
    sort_order  integer     NOT NULL DEFAULT 0,
    created_by  uuid        REFERENCES public.users (id),
    updated_by  uuid        REFERENCES public.users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

CREATE INDEX IF NOT EXISTS idx_mission_members_mission_id
    ON public.mission_members (mission_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_mission_members_user_id
    ON public.mission_members (user_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.mission_acceptance_records (
    mission_id       uuid        PRIMARY KEY REFERENCES public.missions (id),
    selection_id     uuid        NOT NULL UNIQUE,
    requirement_id   uuid        NOT NULL,
    role             text        NOT NULL CHECK (role IN ('owner', 'leader')),
    reviewer_id      uuid        NOT NULL,
    execution_pd_id  uuid        NOT NULL,
    assignment_state text        NOT NULL CHECK (assignment_state IN ('assigned', 'pending_pmo')),
    snapshot_ids     jsonb       NOT NULL DEFAULT '[]'::jsonb,
    result           text        CHECK (result IN ('passed', 'conditional_passed', 'failed')),
    result_version   bigint      NOT NULL DEFAULT 0 CHECK (result_version >= 0),
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.agents (
    id             uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    name           varchar(255) NOT NULL,
    description    text         NOT NULL DEFAULT '',
    instruction    text         NOT NULL DEFAULT '',
    scope_type     varchar(32)  NOT NULL DEFAULT 'personal',
    scene          varchar(64)  NOT NULL DEFAULT '',
    version        varchar(32)  NOT NULL DEFAULT '1.0.0',
    call_count     bigint       NOT NULL DEFAULT 0,
    favorite_count bigint       NOT NULL DEFAULT 0,
    owner_user_id  uuid         REFERENCES public.users (id),
    extra          jsonb        NOT NULL DEFAULT '{}'::jsonb,
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz
);

CREATE INDEX IF NOT EXISTS idx_agents_scope_owner
    ON public.agents (scope_type, owner_user_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.prompt_templates (
    id               varchar(36)  PRIMARY KEY,
    platform         varchar(20)  NOT NULL,
    template_content text         NOT NULL,
    version          varchar(32)  NOT NULL DEFAULT '0.1.9',
    is_active        smallint     NOT NULL DEFAULT 1,
    description      varchar(255),
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_prompt_templates_platform_active
    ON public.prompt_templates (platform, is_active);

CREATE TABLE IF NOT EXISTS public.query_views (
    id         uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    name       varchar(255) NOT NULL,
    entity     varchar(64)  NOT NULL,
    scope      varchar(32)  NOT NULL DEFAULT 'personal',
    visibility varchar(32)  NOT NULL DEFAULT 'private',
    space_id   uuid         REFERENCES public.spaces (id),
    filter     jsonb        NOT NULL DEFAULT '{}'::jsonb,
    group_by   jsonb        NOT NULL DEFAULT '{}'::jsonb,
    sort       jsonb        NOT NULL DEFAULT '[]'::jsonb,
    columns    jsonb        NOT NULL DEFAULT '[]'::jsonb,
    fixed_left jsonb        NOT NULL DEFAULT 'null'::jsonb,
    page_size  integer      NOT NULL DEFAULT 20,
    created_by uuid         NOT NULL REFERENCES public.users (id),
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now(),
    deleted_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_query_views_entity_scope_space
    ON public.query_views (entity, scope, space_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_query_views_created_by
    ON public.query_views (created_by)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.query_view_members (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    view_id    uuid        NOT NULL REFERENCES public.query_views (id) ON DELETE CASCADE,
    user_id    uuid        REFERENCES public.users (id),
    group_id   uuid        REFERENCES public.user_groups (id),
    permission varchar(32) NOT NULL DEFAULT 'read',
    created_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid        NOT NULL REFERENCES public.users (id),
    updated_by uuid        REFERENCES public.users (id),
    deleted_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_query_view_members_view_id
    ON public.query_view_members (view_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_query_view_members_user_id
    ON public.query_view_members (user_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_query_view_members_group_id
    ON public.query_view_members (group_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.user_view_pins (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL,
    view_id    uuid        NOT NULL REFERENCES public.query_views (id) ON DELETE CASCADE,
    pinned_at  timestamptz NOT NULL DEFAULT now(),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, view_id)
);

CREATE INDEX IF NOT EXISTS idx_user_view_pins_user_id
    ON public.user_view_pins (user_id);
CREATE INDEX IF NOT EXISTS idx_user_view_pins_view_id
    ON public.user_view_pins (view_id);

CREATE TABLE IF NOT EXISTS public.knowledge_bases (
    id          uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid         NOT NULL REFERENCES public.spaces (id),
    business_id uuid         REFERENCES public.business (id),
    name        varchar(255) NOT NULL,
    description text         NOT NULL DEFAULT '',
    repo_url    text         NOT NULL DEFAULT '',
    branch      varchar(128) NOT NULL DEFAULT 'main',
    provider    varchar(64)  NOT NULL DEFAULT 'gitlab',
    token       text         NOT NULL DEFAULT '',
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

CREATE INDEX IF NOT EXISTS idx_knowledge_bases_space_business
    ON public.knowledge_bases (space_id, business_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.knowledge_base_permissions (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    knowledge_base_id uuid        NOT NULL REFERENCES public.knowledge_bases (id) ON DELETE CASCADE,
    grant_type        varchar(32) NOT NULL,
    business_id       uuid        REFERENCES public.business (id),
    user_id           uuid        REFERENCES public.users (id),
    permission        varchar(32) NOT NULL DEFAULT 'WRITE',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    created_by        uuid        REFERENCES public.users (id),
    updated_by        uuid        REFERENCES public.users (id),
    deleted_at        timestamptz
);

CREATE INDEX IF NOT EXISTS idx_kb_permissions_kb_id
    ON public.knowledge_base_permissions (knowledge_base_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.requirement_node_members (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id       uuid        NOT NULL REFERENCES public.requirements (id) ON DELETE CASCADE,
    requirement_node_id  uuid        NOT NULL REFERENCES public.requirement_nodes (id) ON DELETE CASCADE,
    role_id              uuid        REFERENCES public.roles (id),
    user_id              uuid        NOT NULL REFERENCES public.users (id),
    part_status          varchar(32) NOT NULL DEFAULT 'pending',
    is_primary           boolean     NOT NULL DEFAULT false,
    sort_order           integer     NOT NULL DEFAULT 0,
    completed_at         timestamptz,
    completed_by_user_id uuid        REFERENCES public.users (id),
    remark               text,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    created_by           uuid        REFERENCES public.users (id),
    updated_by           uuid        REFERENCES public.users (id),
    deleted_at           timestamptz,
    extra                jsonb       NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_requirement_node_members_node_user
    ON public.requirement_node_members (requirement_node_id, user_id)
    WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_requirement_node_members_req_id
    ON public.requirement_node_members (requirement_id)
    WHERE deleted_at IS NULL;


-- ===========================================================================
-- 2. Iterations
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_iterations_and_calendars.sql
-- iterations + iteration_calendars（迭代管理）
-- Spec: docs/product/迭代管理/技术方案.md

CREATE TABLE IF NOT EXISTS public.iterations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    year            integer      NOT NULL,
    sequence        integer      NOT NULL,
    iteration_type  varchar(16)  NOT NULL,
    name            varchar(64)  NOT NULL,
    start_date      date         NOT NULL,
    end_date        date         NOT NULL,
    source          varchar(16)  NOT NULL,
    created_by      uuid         NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz  NULL,
    CONSTRAINT iterations_type_check CHECK (iteration_type IN ('week', 'biweek')),
    CONSTRAINT iterations_source_check CHECK (source IN ('manual', 'auto')),
    CONSTRAINT iterations_sequence_positive CHECK (sequence > 0),
    CONSTRAINT iterations_date_range CHECK (end_date >= start_date)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_iterations_year_type_seq_active
    ON public.iterations (year, iteration_type, sequence)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_start_date
    ON public.iterations (start_date)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_deleted_at
    ON public.iterations (deleted_at);

CREATE INDEX IF NOT EXISTS idx_iterations_created_by
    ON public.iterations (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.iteration_calendars (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    iteration_id    uuid         NOT NULL,
    phase_key       varchar(64)  NOT NULL,
    actual_start    date         NOT NULL,
    actual_end      date         NOT NULL,
    is_manual       boolean      NOT NULL DEFAULT false,
    created_by      uuid         NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz  NULL,
    CONSTRAINT iteration_calendars_iteration_id_fkey
        FOREIGN KEY (iteration_id) REFERENCES public.iterations (id),
    CONSTRAINT iteration_calendars_date_range CHECK (actual_end >= actual_start)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_iteration_calendars_iter_phase_active
    ON public.iteration_calendars (iteration_id, phase_key)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_range
    ON public.iteration_calendars (actual_start, actual_end)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_iteration_id
    ON public.iteration_calendars (iteration_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_created_by
    ON public.iteration_calendars (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;

-- Source baseline: apps/backend/sql/migrations/add_iteration_created_by.sql
-- iterations / iteration_calendars 增加 created_by（创建人 UUID）
-- Spec: docs/product/迭代管理/技术方案.md

ALTER TABLE public.iterations
    ADD COLUMN IF NOT EXISTS created_by uuid NULL;

ALTER TABLE public.iteration_calendars
    ADD COLUMN IF NOT EXISTS created_by uuid NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_created_by
    ON public.iterations (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_created_by
    ON public.iteration_calendars (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;


-- ===========================================================================
-- 3. Bugs extensions & progress
-- ===========================================================================


-- Source baseline: scripts/sql/V035__bug_documents.sql
CREATE TABLE IF NOT EXISTS public.bug_documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bug_id uuid NOT NULL REFERENCES public.bugs (id),
    kind varchar(16) NOT NULL,
    title varchar(512) NOT NULL DEFAULT '',
    source_url text,
    object_key text,
    format varchar(32) NOT NULL DEFAULT '',
    mime_type varchar(128) NOT NULL DEFAULT '',
    file_name varchar(512) NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0,
    created_by uuid,
    updated_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT bug_documents_kind_check CHECK (kind IN ('FILE', 'LINK'))
);

CREATE INDEX IF NOT EXISTS idx_bug_documents_bug_active
    ON public.bug_documents (bug_id, created_at DESC)
    WHERE deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/add_bug_tags.sql
-- bug ↔ tag bindings
-- Spec: docs/product/标签功能/技术方案.md

CREATE TABLE IF NOT EXISTS public.bug_tags (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bug_id      uuid         NOT NULL,
    tag_id      uuid         NOT NULL,
    created_by  uuid         NULL,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    deleted_at  timestamptz  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_bug_tags_active
    ON public.bug_tags (bug_id, tag_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_bug_tags_tag
    ON public.bug_tags (tag_id)
    WHERE deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/add_bug_progress_engine.sql
-- Apply through the migration pipeline. Historical suspension timestamps must
-- be backfilled from status events, never from created_at or updated_at.
ALTER TABLE public.bugs ADD COLUMN IF NOT EXISTS progress_revision BIGINT NOT NULL DEFAULT 1;

ALTER TABLE public.bugs ADD COLUMN IF NOT EXISTS last_suspended_at TIMESTAMPTZ;

CREATE TABLE IF NOT EXISTS public.bug_progress_result_history (
    id UUID PRIMARY KEY,
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    source_revision BIGINT NOT NULL CHECK (source_revision > 0),
    engine_generation BIGINT NOT NULL CHECK (engine_generation > 0),
    calculation_id TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL,
    context_fetched_at TIMESTAMPTZ NOT NULL,
    trigger_cause TEXT NOT NULL,
    result_json JSONB NOT NULL,
    semantic_hash TEXT NOT NULL,
    evaluated_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (bug_id, engine_generation)
);

CREATE TABLE IF NOT EXISTS public.bug_progress_current (
    bug_id UUID PRIMARY KEY REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    source_revision BIGINT NOT NULL,
    engine_generation BIGINT NOT NULL,
    result_id UUID NOT NULL REFERENCES public.bug_progress_result_history(id),
    calculation_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    result_json JSONB NOT NULL,
    semantic_hash TEXT NOT NULL,
    calculation_state TEXT NOT NULL CHECK (calculation_state IN ('VALID','DATA_ERROR','UPDATING','REMOVED')),
    action_required BOOLEAN NOT NULL,
    urgency TEXT NOT NULL CHECK (urgency IN ('RED','YELLOW','GREEN','NONE')),
    next_handler_user_ids JSONB NOT NULL CHECK (jsonb_typeof(next_handler_user_ids)='array'),
    deadline_at TIMESTAMPTZ,
    next_evaluation_at TIMESTAMPTZ,
    evaluated_at TIMESTAMPTZ NOT NULL,
    last_published_semantic_hash TEXT NOT NULL DEFAULT '',
    abee_comment_id TEXT NOT NULL DEFAULT '',
    abee_published_at TIMESTAMPTZ,
    abee_projection_status TEXT NOT NULL DEFAULT 'NOT_REQUIRED',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bug_progress_current_due ON public.bug_progress_current(next_evaluation_at)
    WHERE next_evaluation_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_bug_progress_current_workspace ON public.bug_progress_current(workspace_id, bug_id);

CREATE TABLE IF NOT EXISTS public.bug_progress_trigger_outbox (
    id UUID PRIMARY KEY,
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    workspace_id UUID NOT NULL,
    event_payload JSONB NOT NULL,
    traceparent TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'PENDING' CHECK (state IN ('PENDING','RUNNING','FAILED_RETRYABLE')),
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    attempts INTEGER NOT NULL DEFAULT 0,
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_bug_progress_trigger_claim
    ON public.bug_progress_trigger_outbox(available_at, created_at);

CREATE INDEX IF NOT EXISTS idx_bugs_progress_scan ON public.bugs(space_id,id);


-- ===========================================================================
-- 4. Work-item acceptance reports & environment acceptances
-- ===========================================================================


-- Source baseline: apps/backend/sql/bootstrap/acceptance_report_init.sql
-- REQ-5210：验收报告 / Checklist 模板功能的全量初始化脚本。
--
-- 使用前提：public.users、public.requirements、public.work_items、
-- public.task_artifacts、public.bugs 已存在，且执行账号可创建 pgcrypto 扩展。
-- 本文件用于尚未初始化本功能的环境；已上线环境请按 sql/migrations/ 下的增量迁移执行。
-- 脚本可重复执行，不会覆盖已有模板或报告数据。

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS public.acceptance_checklist_templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    version INTEGER NOT NULL,
    content JSONB NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'DRAFT',
    published_at TIMESTAMPTZ,
    published_by UUID REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT acceptance_checklist_templates_version_key UNIQUE (version),
    CONSTRAINT acceptance_checklist_templates_status_check
        CHECK (status IN ('DRAFT', 'PUBLISHED', 'RETIRED')),
    CONSTRAINT acceptance_checklist_templates_content_check
        CHECK (jsonb_typeof(content) = 'object')
);

-- 同一时刻只允许一个新报告使用已发布版本；历史版本保留为 RETIRED。
CREATE UNIQUE INDEX IF NOT EXISTS ux_acceptance_checklist_templates_one_published
    ON public.acceptance_checklist_templates (status)
    WHERE status = 'PUBLISHED';

CREATE TABLE IF NOT EXISTS public.work_item_acceptance_reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    requirement_id UUID NOT NULL REFERENCES public.requirements(id),
    environment VARCHAR(16) NOT NULL,
    -- 当前草稿；任务未完成时展示并允许继续编辑。
    content JSONB NOT NULL DEFAULT '{}'::jsonb,
    checklist_template_version INTEGER NOT NULL
        REFERENCES public.acceptance_checklist_templates(version),
    -- 最近一次提交的不可变展示快照；任务完成后只展示此字段。
    last_submitted_content JSONB,
    -- 首次初始化时的上游来源，不作为后续自动同步依据。
    source_work_item_id UUID REFERENCES public.work_items(id),
    source_report_version INTEGER,
    initialized_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    report_artifact_id UUID REFERENCES public.task_artifacts(id),
    -- 乐观锁版本；每次保存或提交均递增，不会自动完成 work_item。
    version INTEGER NOT NULL DEFAULT 1,
    last_submitted_at TIMESTAMPTZ,
    last_submitted_by UUID REFERENCES public.users(id),
    submission_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT work_item_acceptance_reports_work_item_key UNIQUE (work_item_id),
    CONSTRAINT work_item_acceptance_reports_environment_check
        CHECK (environment IN ('test', 'pre_release', 'production')),
    CONSTRAINT work_item_acceptance_reports_content_check
        CHECK (jsonb_typeof(content) = 'object'),
    CONSTRAINT work_item_acceptance_reports_last_submitted_content_check
        CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object'),
    CONSTRAINT work_item_acceptance_reports_version_check CHECK (version > 0),
    CONSTRAINT work_item_acceptance_reports_submission_count_check CHECK (submission_count >= 0),
    CONSTRAINT work_item_acceptance_reports_source_check CHECK (
        (environment = 'test' AND source_work_item_id IS NULL AND source_report_version IS NULL)
        OR (
            environment IN ('pre_release', 'production')
            AND (
                (source_work_item_id IS NULL AND source_report_version IS NULL)
                OR (source_work_item_id IS NOT NULL AND source_report_version IS NOT NULL)
            )
        )
    )
);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_reports_requirement_environment
    ON public.work_item_acceptance_reports (requirement_id, environment, updated_at DESC);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_reports_source_work_item
    ON public.work_item_acceptance_reports (source_work_item_id)
    WHERE source_work_item_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.work_item_acceptance_report_bugs (
    report_id UUID NOT NULL REFERENCES public.work_item_acceptance_reports(id),
    bug_id UUID NOT NULL REFERENCES public.bugs(id),
    sort_order INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    PRIMARY KEY (report_id, bug_id),
    CONSTRAINT work_item_acceptance_report_bugs_sort_order_check CHECK (sort_order > 0)
);

CREATE INDEX IF NOT EXISTS idx_work_item_acceptance_report_bugs_bug
    ON public.work_item_acceptance_report_bugs (bug_id, report_id);

-- Source baseline: apps/backend/sql/migrations/20261009_acceptance_report_draft_owner.sql
ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_key;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_owner_key;

CREATE UNIQUE INDEX IF NOT EXISTS ux_work_item_acceptance_reports_work_item_owner
    ON public.work_item_acceptance_reports (work_item_id, created_by);

-- Source baseline: apps/backend/sql/migrations/20261009_acceptance_report_single_report_per_work_item.sql
ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_owner_key;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_work_item_key;

DROP INDEX IF EXISTS public.ux_work_item_acceptance_reports_work_item_owner;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_source_check;

ALTER TABLE public.work_item_acceptance_reports
    ADD CONSTRAINT work_item_acceptance_reports_work_item_key UNIQUE (work_item_id),
    ADD CONSTRAINT work_item_acceptance_reports_source_check CHECK (
        (environment = 'test' AND source_work_item_id IS NULL AND source_report_version IS NULL)
        OR (
            environment IN ('pre_release', 'production')
            AND (
                (source_work_item_id IS NULL AND source_report_version IS NULL)
                OR (source_work_item_id IS NOT NULL AND source_report_version IS NOT NULL)
            )
        )
    );

-- Source baseline: apps/backend/sql/migrations/20261014_acceptance_report_submitted_content.sql
ALTER TABLE public.work_item_acceptance_reports
    ADD COLUMN IF NOT EXISTS last_submitted_content JSONB;

ALTER TABLE public.work_item_acceptance_reports
    DROP CONSTRAINT IF EXISTS work_item_acceptance_reports_last_submitted_content_check;

ALTER TABLE public.work_item_acceptance_reports
    ADD CONSTRAINT work_item_acceptance_reports_last_submitted_content_check
    CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object');

-- Source baseline: apps/backend/sql/migrations/20261022_req7193_environment_acceptance.sql
-- REQ-7193: pre-release and production confirmations are separate from the
-- existing test acceptance report. No historical rows are copied or changed.
CREATE TABLE IF NOT EXISTS public.work_item_environment_acceptances (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_id UUID NOT NULL UNIQUE REFERENCES public.work_items(id),
    requirement_id UUID NOT NULL REFERENCES public.requirements(id),
    environment VARCHAR(16) NOT NULL CHECK (environment IN ('pre_release', 'production')),
    content JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(content) = 'object'),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    submission_count INTEGER NOT NULL DEFAULT 0 CHECK (submission_count >= 0),
    last_submitted_at TIMESTAMPTZ,
    last_submitted_by UUID REFERENCES public.users(id),
    last_submitted_content JSONB,
    test_snapshot JSONB,
    pre_release_snapshot JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_by UUID REFERENCES public.users(id),
    updated_by UUID REFERENCES public.users(id),
    CONSTRAINT environment_acceptance_submitted_content_check
        CHECK (last_submitted_content IS NULL OR jsonb_typeof(last_submitted_content) = 'object'),
    CONSTRAINT environment_acceptance_test_snapshot_check
        CHECK (test_snapshot IS NULL OR jsonb_typeof(test_snapshot) = 'object'),
    CONSTRAINT environment_acceptance_pre_snapshot_check
        CHECK (pre_release_snapshot IS NULL OR jsonb_typeof(pre_release_snapshot) = 'object'),
    CONSTRAINT environment_acceptance_submission_check
        CHECK ((submission_count = 0 AND last_submitted_at IS NULL) OR
               (submission_count > 0 AND last_submitted_at IS NOT NULL AND last_submitted_content IS NOT NULL))
);

CREATE INDEX IF NOT EXISTS idx_work_item_environment_acceptances_requirement
    ON public.work_item_environment_acceptances (requirement_id, environment, last_submitted_at DESC);

-- Source baseline: apps/backend/sql/migrations/20261106_product_acceptance_pool_time_archive.sql
SET LOCAL lock_timeout = '5s';

ALTER TABLE IF EXISTS public.work_item_acceptance_reports
 DROP COLUMN IF EXISTS last_submitted_version,
 DROP COLUMN IF EXISTS last_submitted_bug_ids;


-- ===========================================================================
-- 5. Feedback Center
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_feedback_center.sql
CREATE SEQUENCE IF NOT EXISTS public.feedback_number_seq;

CREATE TABLE IF NOT EXISTS public.feedback_tickets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_no TEXT NOT NULL UNIQUE DEFAULT ('FB-' || nextval('public.feedback_number_seq')),
    space_id UUID NOT NULL REFERENCES public.spaces(id),
    feedback_type TEXT NOT NULL CHECK (feedback_type IN ('suggestion', 'issue')),
    title TEXT NOT NULL,
    description TEXT NOT NULL,
    business_id UUID NULL REFERENCES public.business(id),
    user_info JSONB NOT NULL DEFAULT '{}',
    attributes JSONB NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes) = 'object'),
    stage TEXT NOT NULL DEFAULT 'pending_acceptance'
        CHECK (stage IN ('pending_acceptance', 'processing', 'pending_confirmation', 'pending_review', 'closed')),
    current_step TEXT NOT NULL DEFAULT 'acceptance',
    is_suspended BOOLEAN NOT NULL DEFAULT false,
    suspend_reason TEXT NULL,
    resolution TEXT NULL,
    node_data JSONB NOT NULL DEFAULT '{}',
    node_result_validity JSONB NOT NULL DEFAULT '{}',
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    cycle_no INTEGER NOT NULL DEFAULT 1 CHECK (cycle_no > 0),
    node_attempt INTEGER NOT NULL DEFAULT 1 CHECK (node_attempt > 0),
    created_by UUID NOT NULL REFERENCES public.users(id),
    updated_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    closed_at TIMESTAMPTZ NULL,
    CONSTRAINT feedback_step_matches_stage CHECK (
        (stage = 'pending_acceptance' AND current_step = 'acceptance') OR
        (stage = 'processing' AND feedback_type = 'suggestion' AND current_step = 'suggestion_evaluation') OR
        (stage = 'processing' AND feedback_type = 'issue' AND current_step IN ('issue_evaluation', 'issue_processing')) OR
        (stage = 'pending_confirmation' AND current_step = 'ts_confirmation') OR
        (stage = 'pending_review' AND current_step = 'ts_review') OR
        (stage = 'closed' AND current_step = 'closed')
    ),
    CONSTRAINT feedback_suspend_stage CHECK (NOT is_suspended OR
        (feedback_type = 'suggestion' AND stage = 'processing') OR
        (feedback_type = 'issue' AND stage = 'pending_confirmation')),
    CONSTRAINT feedback_json_objects CHECK (
        jsonb_typeof(user_info) = 'object' AND jsonb_typeof(node_data) = 'object'
        AND jsonb_typeof(node_result_validity) = 'object')
);

ALTER TABLE public.feedback_tickets ADD COLUMN IF NOT EXISTS attributes JSONB NOT NULL DEFAULT '{}' CHECK(jsonb_typeof(attributes) = 'object');

CREATE INDEX IF NOT EXISTS idx_feedback_space_updated
    ON public.feedback_tickets (space_id, updated_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_feedback_space_state
    ON public.feedback_tickets (space_id, is_suspended, stage);

CREATE TABLE IF NOT EXISTS public.feedback_participants (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    role_code TEXT NOT NULL,
    user_id UUID NOT NULL REFERENCES public.users(id),
    created_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL REFERENCES public.users(id)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_participants_active
    ON public.feedback_participants (feedback_id, role_code, user_id) WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_feedback_participant_user
    ON public.feedback_participants (user_id, feedback_id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.feedback_links (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    requirement_id UUID NULL REFERENCES public.requirements(id),
    bug_id UUID NULL REFERENCES public.bugs(id),
    source TEXT NOT NULL DEFAULT 'existing' CHECK (source IN ('existing', 'created')),
    created_by UUID NOT NULL REFERENCES public.users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ NULL,
    deleted_by UUID NULL REFERENCES public.users(id),
    CONSTRAINT feedback_link_one_target CHECK ((requirement_id IS NOT NULL) <> (bug_id IS NOT NULL))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_requirement_active
    ON public.feedback_links (feedback_id, requirement_id) WHERE deleted_at IS NULL AND requirement_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_bug_active
    ON public.feedback_links (feedback_id, bug_id) WHERE deleted_at IS NULL AND bug_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.feedback_node_submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    feedback_id UUID NOT NULL REFERENCES public.feedback_tickets(id),
    module_key TEXT NOT NULL CHECK (module_key IN ('suggestionEvaluation', 'issueEvaluation', 'issueProcessing', 'confirmation', 'review')),
    action TEXT NOT NULL,
    submitted_by UUID NOT NULL REFERENCES public.users(id),
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    cycle_no INTEGER NOT NULL CHECK (cycle_no > 0),
    node_attempt INTEGER NOT NULL CHECK (node_attempt > 0),
    submitted_version BIGINT NOT NULL CHECK (submitted_version > 0),
    snapshot JSONB NOT NULL CHECK (jsonb_typeof(snapshot) = 'object'),
    operation_id TEXT NOT NULL,
    CONSTRAINT uk_feedback_submission_instance UNIQUE (feedback_id, cycle_no, node_attempt, module_key)
);

CREATE INDEX IF NOT EXISTS idx_feedback_submissions_history
    ON public.feedback_node_submissions (feedback_id, submitted_version DESC, id DESC);

ALTER TABLE public.attachments
    ADD COLUMN IF NOT EXISTS storage_object_id UUID NULL REFERENCES public.storage_objects(id),
    ADD COLUMN IF NOT EXISTS module_key TEXT NULL,
    ADD COLUMN IF NOT EXISTS created_by UUID NULL REFERENCES public.users(id),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS deleted_by UUID NULL REFERENCES public.users(id);

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'public.attachments'::regclass AND conname = 'feedback_attachment_storage_required') THEN
        ALTER TABLE public.attachments ADD CONSTRAINT feedback_attachment_storage_required CHECK (
            entity_type <> 'feedback' OR (storage_object_id IS NOT NULL AND created_by IS NOT NULL
                AND module_key IS NOT NULL AND module_key IN ('description', 'suggestionEvaluation', 'issueEvaluation', 'issueProcessing', 'confirmation', 'review')));
    END IF;
END $$;

CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_attachment_active
    ON public.attachments (entity_id, module_key, storage_object_id) WHERE entity_type = 'feedback' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_attachment_storage_object ON public.attachments (storage_object_id) WHERE storage_object_id IS NOT NULL;

-- Actor + key is global across feedback operations. Ordinary HTTP/Agent audits are excluded.
CREATE UNIQUE INDEX IF NOT EXISTS uk_feedback_audit_receipt
    ON public.audit_logs (actor_id, (context ->> 'idempotencyKey'))
    WHERE resource_type = 'FEEDBACK' AND context ->> 'recordKind' = 'feedback_mutation';

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid = 'public.audit_logs'::regclass AND conname = 'feedback_audit_receipt_required') THEN
        ALTER TABLE public.audit_logs ADD CONSTRAINT feedback_audit_receipt_required CHECK (
            NOT COALESCE(resource_type = 'FEEDBACK' AND context ->> 'recordKind' = 'feedback_mutation', false)
            OR (actor_id IS NOT NULL AND COALESCE(jsonb_typeof(context -> 'idempotencyKey') = 'string'
                AND length(btrim(context ->> 'idempotencyKey')) > 0, false)));
    END IF;
END $$;

-- Formal results and successful mutation receipts are append-only. Generic
-- audit maintenance must exclude feedback receipts instead of erasing retry identity.
CREATE OR REPLACE FUNCTION public.protect_feedback_history() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'feedback_node_submissions' THEN
        RAISE EXCEPTION 'feedback node submissions are immutable' USING ERRCODE = '23514';
    END IF;
    IF OLD.resource_type = 'FEEDBACK' AND OLD.context ->> 'recordKind' = 'feedback_mutation' THEN
        RAISE EXCEPTION 'feedback mutation receipts are immutable' USING ERRCODE = '23514';
    END IF;
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS protect_feedback_submission ON public.feedback_node_submissions;

CREATE TRIGGER protect_feedback_submission BEFORE UPDATE OR DELETE ON public.feedback_node_submissions
    FOR EACH ROW EXECUTE FUNCTION public.protect_feedback_history();

DROP TRIGGER IF EXISTS protect_feedback_receipt ON public.audit_logs;

CREATE TRIGGER protect_feedback_receipt BEFORE UPDATE OR DELETE ON public.audit_logs
    FOR EACH ROW EXECUTE FUNCTION public.protect_feedback_history();

-- Source baseline: apps/backend/sql/migrations/add_feedback_progression.sql
ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS processing_generation BIGINT NOT NULL DEFAULT 0;

ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS processing_submitted BOOLEAN NOT NULL DEFAULT FALSE;

-- Existing drafts are not implicitly submitted. Their next explicit submission arms the worker.
CREATE TABLE IF NOT EXISTS feedback_progression_jobs (
 id UUID PRIMARY KEY,
 feedback_id UUID NOT NULL REFERENCES feedback_tickets(id),
 processing_generation BIGINT NOT NULL,
 status TEXT NOT NULL CHECK (status IN ('pending','waiting','retry','blocked','done','obsolete')),
 retry_count INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',
 request_id TEXT NOT NULL DEFAULT '',
 last_revision TEXT NOT NULL DEFAULT '',
 next_retry_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 UNIQUE (feedback_id, processing_generation)
);

ALTER TABLE feedback_progression_jobs ADD COLUMN IF NOT EXISTS submitted_by UUID NULL REFERENCES users(id),
 ADD COLUMN IF NOT EXISTS last_state TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_feedback_progression_due ON feedback_progression_jobs(next_retry_at, id) WHERE status IN ('pending','waiting','retry');

-- Source baseline: apps/backend/sql/migrations/20261109_feedback_optimizations.sql
ALTER TABLE feedback_tickets ADD COLUMN IF NOT EXISTS feedback_source TEXT NULL;

ALTER TABLE feedback_tickets
    ADD COLUMN IF NOT EXISTS terminated_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS terminated_duration_ms BIGINT NOT NULL DEFAULT 0 CHECK (terminated_duration_ms >= 0),
    ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL,
    ADD COLUMN IF NOT EXISTS deleted_by UUID NULL;

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='feedback_tickets'::regclass AND conname='ck_feedback_source') THEN
        ALTER TABLE feedback_tickets ADD CONSTRAINT ck_feedback_source CHECK (feedback_source IS NULL OR feedback_source IN ('客户','问题转建议','咨询转建议'));
    END IF;
END $$;

-- Keep old suspended TS records readable/resumable; new suspends are authorized at PD/QC only.
ALTER TABLE feedback_tickets DROP CONSTRAINT IF EXISTS feedback_suspend_stage;

ALTER TABLE feedback_tickets ADD CONSTRAINT feedback_suspend_stage CHECK (NOT is_suspended OR
    (feedback_type='suggestion' AND stage='processing') OR
    (feedback_type='issue' AND stage IN ('processing','pending_confirmation')));

CREATE TABLE IF NOT EXISTS feedback_chat_bindings (
    feedback_id UUID NOT NULL REFERENCES feedback_tickets(id),
    chat_id VARCHAR(128) NOT NULL CHECK (btrim(chat_id) <> ''),
    chat_name VARCHAR(255) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (feedback_id, chat_id)
);


-- ===========================================================================
-- 6. Agents, Skills extensions & MCP statistics
-- ===========================================================================


-- Source baseline: scripts/sql/V031__agent_favorites.sql
CREATE TABLE IF NOT EXISTS public.agent_favorites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    agent_id UUID NOT NULL REFERENCES public.agents(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, agent_id)
);

CREATE INDEX IF NOT EXISTS idx_agent_favorites_agent_id ON public.agent_favorites(agent_id);

CREATE INDEX IF NOT EXISTS idx_agent_favorites_user_id ON public.agent_favorites(user_id);

-- Source baseline: apps/backend/sql/migrations/add_agent_skill_bindings.sql
-- Agent ↔ Skill 绑定表
-- 代码引用：
--   apps/backend/internal/handler/agent_handler.go (agentSkillBindingRow / TableName "agent_skill_bindings")
--   apps/backend/internal/logic/inner_task_components_logic.go
-- 此前仓库缺少对应迁移（既无 SQL 也无 AutoMigrate），本地库无此表，
-- 导致 GET /api/agents/:id/skills 报 relation "agent_skill_bindings" does not exist (42P01)。
--
-- 类型说明：agent_id 对齐 agents.id（character varying），skill_id 亦用 varchar，
-- 由 GORM 传字符串、Postgres 按列推断，避免 uuid = text 的算子缺失问题。

CREATE TABLE IF NOT EXISTS public.agent_skill_bindings (
    id          VARCHAR(64) PRIMARY KEY,
    agent_id    VARCHAR(64) NOT NULL,
    skill_id    VARCHAR(64) NOT NULL,
    skill_key   VARCHAR(255) NOT NULL DEFAULT '',
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at  TIMESTAMPTZ
);

-- 按 agent 查询绑定（ListAgentSkills：where deleted_at is null and agent_id = ? order by sort_order）
CREATE INDEX IF NOT EXISTS idx_agent_skill_bindings_agent
    ON public.agent_skill_bindings (agent_id, sort_order)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_agent_skill_bindings_skill
    ON public.agent_skill_bindings (skill_id)
    WHERE deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/add_agent_skill_disabled.sql
-- Keep existing Agent Skill bindings enabled by default.
ALTER TABLE public.agent_skill_bindings
    ADD COLUMN IF NOT EXISTS disabled boolean NOT NULL DEFAULT false;

-- Source baseline: apps/backend/sql/migrations/add_agent_external_operations.sql
CREATE TABLE IF NOT EXISTS public.agent_external_operations (
 operation_id uuid PRIMARY KEY,
 actor_id text NOT NULL,
 tool text NOT NULL,
 target_key text NOT NULL,
 dedupe_key text NOT NULL,
 fingerprint text NOT NULL,
 state text NOT NULL CHECK(state IN ('prepared','succeeded','failed','processing','unknown')),
 attempt integer NOT NULL DEFAULT 1 CHECK(attempt > 0),
 result jsonb NOT NULL DEFAULT '{}'::jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(actor_id,tool,target_key,dedupe_key)
);

COMMENT ON TABLE public.agent_external_operations IS 'Agent external write intents and receipts; unknown/prepared must reconcile, never blindly retry';

-- Source baseline: scripts/sql/V020__skill_favorites_and_usage_events.sql
-- SkillHub 收藏关系与执行页明确选择事件。
-- 收藏按用户 + Skill 幂等；使用事件按任务 + Skill 幂等。

CREATE TABLE IF NOT EXISTS public.skill_favorites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    skill_id    UUID NOT NULL REFERENCES public.skills (id),
    user_id     UUID NOT NULL REFERENCES public.users (id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_favorites_user_created
    ON public.skill_favorites (user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_favorites_skill
    ON public.skill_favorites (skill_id);

CREATE TABLE IF NOT EXISTS public.skill_usage_events (
    id                   UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id              UUID NOT NULL REFERENCES public.requirement_tasks (id),
    user_id              UUID NOT NULL REFERENCES public.users (id),
    skill_id             UUID NOT NULL REFERENCES public.skills (id),
    template_node_id     UUID REFERENCES public.requirement_template_nodes (id),
    requirement_node_id  UUID NOT NULL REFERENCES public.requirement_nodes (id),
    work_item_id         UUID REFERENCES public.work_items (id),
    created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (task_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_usage_user_template_skill
    ON public.skill_usage_events (user_id, template_node_id, skill_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_usage_user_runtime_skill
    ON public.skill_usage_events (user_id, requirement_node_id, skill_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_skill_usage_skill_created
    ON public.skill_usage_events (skill_id, created_at DESC);

-- Source baseline: apps/backend/sql/migrations/20261203_mcp_statistics.sql
-- REQ-23874 MCP 使用统计
-- pre 与 prod 共用数据库，只执行一次。先执行本脚本，再发布后端。

CREATE TABLE IF NOT EXISTS public.mcp_stat_calls (
 call_id uuid PRIMARY KEY,
 started_at timestamptz NOT NULL,
 ended_at timestamptz,
 duration_ms bigint CHECK (duration_ms >= 0),
 user_id uuid,
 credential_id uuid,
 client_kind text NOT NULL,
 tool_key text NOT NULL,
 outcome text NOT NULL CHECK (outcome IN ('success','failed','pending','unknown')),
 error_code text NOT NULL DEFAULT '',
 producer_instance uuid NOT NULL,
 ingested_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS mcp_calls_time ON public.mcp_stat_calls (started_at DESC, call_id);

CREATE INDEX IF NOT EXISTS mcp_calls_producer_time ON public.mcp_stat_calls (producer_instance, started_at);

CREATE INDEX IF NOT EXISTS mcp_calls_user ON public.mcp_stat_calls (user_id, started_at DESC);

CREATE INDEX IF NOT EXISTS mcp_calls_tool ON public.mcp_stat_calls (tool_key, started_at DESC);

CREATE TABLE IF NOT EXISTS public.mcp_stat_users (
 user_id uuid PRIMARY KEY,
 first_call_at timestamptz NOT NULL,
 last_call_at timestamptz NOT NULL
);

CREATE TABLE IF NOT EXISTS public.mcp_stat_object_changes (
 action_id text NOT NULL,
 scope_key text NOT NULL,
 object_type text NOT NULL,
 object_id text NOT NULL,
 call_id uuid NOT NULL,
 audit_id uuid NOT NULL,
 actor_id uuid,
 changed_at timestamptz NOT NULL,
 operation text NOT NULL,
 object_number text,
 title_at_change text,
 field_changes jsonb NOT NULL DEFAULT '[]',
 PRIMARY KEY (action_id, scope_key, object_type, object_id)
);

CREATE INDEX IF NOT EXISTS mcp_changes_object ON public.mcp_stat_object_changes (scope_key, object_type, object_id, changed_at DESC);

CREATE INDEX IF NOT EXISTS mcp_changes_actor ON public.mcp_stat_object_changes (actor_id, changed_at DESC);

CREATE INDEX IF NOT EXISTS mcp_changes_time ON public.mcp_stat_object_changes (changed_at DESC);

CREATE INDEX IF NOT EXISTS mcp_changes_call ON public.mcp_stat_object_changes (call_id);

CREATE TABLE IF NOT EXISTS public.mcp_stat_tool_titles (
 tool_key text PRIMARY KEY,
 title text NOT NULL
);

CREATE TABLE IF NOT EXISTS public.mcp_stat_tool_periods (
 tool_key text NOT NULL,
 available_from timestamptz NOT NULL,
 available_to timestamptz,
 domain text NOT NULL,
 access_kind text NOT NULL,
 catalog_version text NOT NULL,
 PRIMARY KEY (tool_key, available_from)
);

CREATE UNIQUE INDEX IF NOT EXISTS mcp_tools_open ON public.mcp_stat_tool_periods (tool_key) WHERE available_to IS NULL;

CREATE TABLE IF NOT EXISTS public.mcp_stat_coverage (
 stream text NOT NULL,
 scope text NOT NULL,
 hour_start timestamptz NOT NULL,
 status text NOT NULL,
 expected_count bigint,
 stored_count bigint NOT NULL DEFAULT 0,
 reason text,
 checked_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY (stream, scope, hour_start)
);

ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_state text;

ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_next_at timestamptz;

ALTER TABLE public.audit_logs ADD COLUMN IF NOT EXISTS mcp_stats_attempts integer;

-- 以下均为部分索引。上线前没有符合条件的行，建索引只需扫描一遍表。
CREATE INDEX IF NOT EXISTS mcp_audit_unclaimed ON public.audit_logs (created_at) WHERE context->>'mcpOrigin' = 'external' AND mcp_stats_state IS NULL;

CREATE INDEX IF NOT EXISTS mcp_audit_pending ON public.audit_logs (mcp_stats_next_at, id) WHERE mcp_stats_state = 'pending';

CREATE INDEX IF NOT EXISTS mcp_audit_call ON public.audit_logs ((context->>'mcpCallId')) WHERE context->>'mcpCallId' IS NOT NULL;

CREATE INDEX IF NOT EXISTS mcp_audit_external_time ON public.audit_logs (created_at) WHERE context->>'mcpOrigin' = 'external';


-- ===========================================================================
-- 7. Workflows & workflow execution runtime
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_workflows.sql
CREATE TABLE IF NOT EXISTS public.workflows (
    id              UUID PRIMARY KEY,
    name            VARCHAR(30) NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    scope_type      VARCHAR(32) NOT NULL DEFAULT 'PERSONAL',
    scope_business_id UUID REFERENCES public.business (id),
    scene           VARCHAR(32) NOT NULL,
    status          VARCHAR(32) NOT NULL DEFAULT 'DRAFT',
    owner_user_id   UUID NOT NULL REFERENCES public.users (id),
    graph           JSONB NOT NULL DEFAULT '{"nodes":[],"edges":[]}'::jsonb,
    call_count      BIGINT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at      TIMESTAMPTZ,
    CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'BUSINESS_LINE', 'ORGANIZATION')),
    CONSTRAINT workflows_status_check CHECK (status IN ('DRAFT', 'PUBLISHED', 'ARCHIVED'))
);

ALTER TABLE public.workflows
    DROP CONSTRAINT IF EXISTS workflows_scope_type_check;

ALTER TABLE public.workflows
    ADD CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'BUSINESS_LINE', 'ORGANIZATION'));

ALTER TABLE public.workflows
    ADD COLUMN IF NOT EXISTS call_count BIGINT NOT NULL DEFAULT 0;

ALTER TABLE public.workflows
    ADD COLUMN IF NOT EXISTS scope_business_id UUID REFERENCES public.business (id);

CREATE TABLE IF NOT EXISTS public.workflow_favorites (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    user_id     UUID NOT NULL REFERENCES public.users (id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, workflow_id)
);

CREATE INDEX IF NOT EXISTS idx_workflow_favorites_workflow_id
    ON public.workflow_favorites (workflow_id);

CREATE INDEX IF NOT EXISTS idx_workflow_favorites_user_id
    ON public.workflow_favorites (user_id);

CREATE TABLE IF NOT EXISTS public.workflow_publications (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    version     INTEGER NOT NULL,
    graph       JSONB NOT NULL,
    created_by  UUID NOT NULL REFERENCES public.users (id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, version)
);

CREATE TABLE IF NOT EXISTS public.workflow_node_bindings (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id   UUID NOT NULL REFERENCES public.workflows (id) ON DELETE CASCADE,
    template_id   UUID NOT NULL REFERENCES public.requirement_templates (id),
    template_name TEXT NOT NULL,
    node_id       UUID NOT NULL REFERENCES public.requirement_template_nodes (id),
    node_name     TEXT NOT NULL,
    is_default    BOOLEAN NOT NULL DEFAULT false,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (workflow_id, template_id, node_id)
);

CREATE INDEX IF NOT EXISTS idx_workflow_node_bindings_target
    ON public.workflow_node_bindings (template_id, node_id);

CREATE UNIQUE INDEX IF NOT EXISTS ux_workflow_node_bindings_default_target
    ON public.workflow_node_bindings (template_id, node_id)
    WHERE is_default = true;

CREATE INDEX IF NOT EXISTS idx_workflow_publications_workflow
    ON public.workflow_publications (workflow_id, version DESC);

CREATE INDEX IF NOT EXISTS idx_workflows_owner_updated
    ON public.workflows (owner_user_id, updated_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_workflows_scope_business
    ON public.workflows (scope_business_id, updated_at DESC)
    WHERE deleted_at IS NULL AND scope_type = 'BUSINESS_LINE';

-- Source baseline: apps/backend/sql/migrations/simplify_workflow_scope_levels.sql
ALTER TABLE public.workflows
    DROP CONSTRAINT IF EXISTS workflows_scope_type_check;

ALTER TABLE public.workflows
    ADD CONSTRAINT workflows_scope_type_check CHECK (scope_type IN ('PERSONAL', 'ORGANIZATION'));

DROP INDEX IF EXISTS public.idx_workflows_scope_business;

-- Source baseline: apps/backend/sql/migrations/20261016_workflow_manual_execution.sql
ALTER TABLE work_items ADD COLUMN IF NOT EXISTS workflow_publication_id uuid REFERENCES workflow_publications(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS ix_work_items_workflow_publication ON work_items(workflow_publication_id) WHERE workflow_publication_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS workflow_execution_instances (
 id uuid PRIMARY KEY, work_item_id uuid NOT NULL REFERENCES work_items(id) ON DELETE RESTRICT,
 creation_request_id uuid NOT NULL, creation_request_hash char(64) NOT NULL, creation_receipt jsonb NOT NULL DEFAULT '{}',
 round_no integer NOT NULL DEFAULT 1 CHECK(round_no > 0), status varchar(16) NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED')),
 current_step_id uuid, state_version bigint NOT NULL DEFAULT 1,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), started_at timestamptz, completed_at timestamptz,
 UNIQUE(work_item_id,round_no), UNIQUE(work_item_id,creation_request_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_workflow_execution_active ON workflow_execution_instances(work_item_id) WHERE status IN ('NOT_STARTED','ACTIVE');

CREATE TABLE IF NOT EXISTS workflow_execution_steps (
 id uuid PRIMARY KEY, instance_id uuid NOT NULL REFERENCES workflow_execution_instances(id) ON DELETE RESTRICT,
 node_key text NOT NULL, step_order integer NOT NULL CHECK(step_order > 0),
 status varchar(16) NOT NULL CHECK(status IN ('LOCKED','READY','CONFIRMED')),
 input_revision bigint NOT NULL DEFAULT 1, state_version bigint NOT NULL DEFAULT 1,
 input_snapshot jsonb NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(instance_id,node_key), UNIQUE(instance_id,step_order), UNIQUE(instance_id,id)
);

DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='fk_workflow_execution_current_step' AND conrelid='workflow_execution_instances'::regclass) THEN
 ALTER TABLE workflow_execution_instances ADD CONSTRAINT fk_workflow_execution_current_step FOREIGN KEY(id,current_step_id) REFERENCES workflow_execution_steps(instance_id,id) ON DELETE RESTRICT;
 END IF;
END $$;

CREATE TABLE IF NOT EXISTS workflow_execution_outputs (
 id uuid PRIMARY KEY, step_id uuid NOT NULL REFERENCES workflow_execution_steps(id) ON DELETE RESTRICT,
 output_id varchar(64) NOT NULL, input_revision bigint NOT NULL DEFAULT 1,
 ai_suggestions jsonb NOT NULL DEFAULT '{}', suggestion_version bigint NOT NULL DEFAULT 1, source_run_id uuid, source_request_sequence bigint NOT NULL DEFAULT 0,
 base_values jsonb NOT NULL DEFAULT '{}', draft_values jsonb NOT NULL DEFAULT '{}', field_sources jsonb NOT NULL DEFAULT '{}',
 draft_version bigint NOT NULL DEFAULT 1, draft_updated_by uuid REFERENCES users(id) ON DELETE RESTRICT,
 created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(), UNIQUE(step_id,output_id)
);

CREATE TABLE IF NOT EXISTS workflow_execution_confirmations (
 id uuid PRIMARY KEY, instance_id uuid NOT NULL REFERENCES workflow_execution_instances(id) ON DELETE RESTRICT, step_id uuid NOT NULL,
 input_revision bigint NOT NULL, actor_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 idempotency_key uuid NOT NULL, request_hash char(64) NOT NULL, action varchar(32) NOT NULL,
 values_snapshot jsonb NOT NULL, resolved_form_schema_snapshot jsonb NOT NULL, response_snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(instance_id,step_id) REFERENCES workflow_execution_steps(instance_id,id) ON DELETE RESTRICT,
 UNIQUE(instance_id,idempotency_key), UNIQUE(step_id,input_revision)
);

-- Published graphs are the sole configuration snapshot. Prevent mutation and
-- removal of a publication referenced by a task or requirement rule snapshot.
CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id THEN RAISE EXCEPTION 'task workflow publication is immutable'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status THEN RAISE EXCEPTION 'workflow task reopening is not supported yet'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND NOT EXISTS (SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS protect_task_workflow_publication ON work_items;

CREATE TRIGGER protect_task_workflow_publication BEFORE UPDATE OF workflow_publication_id, status ON work_items FOR EACH ROW EXECUTE FUNCTION protect_task_workflow_publication();

DROP TRIGGER IF EXISTS protect_workflow_publication_content ON workflow_publications;

CREATE TRIGGER protect_workflow_publication_content BEFORE UPDATE ON workflow_publications FOR EACH ROW EXECUTE FUNCTION protect_task_workflow_publication();

-- A role may have no members yet: its pinned rule must protect the publication
-- even before work_items exists. Includes soft-deleted nodes to retain history.
CREATE OR REPLACE FUNCTION protect_requirement_rule_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF EXISTS (SELECT 1 FROM requirement_nodes n
   WHERE n.default_task_rules::jsonb @> jsonb_build_array(jsonb_build_object('workflowPublicationId', OLD.id::text))) THEN
  RAISE EXCEPTION 'publication is referenced by requirement task rules' USING ERRCODE='23503';
 END IF;
 RETURN OLD;
END $$;

DROP TRIGGER IF EXISTS protect_requirement_rule_publication ON workflow_publications;

CREATE TRIGGER protect_requirement_rule_publication BEFORE DELETE ON workflow_publications
 FOR EACH ROW EXECUTE FUNCTION protect_requirement_rule_publication();

-- Source baseline: apps/backend/sql/migrations/20261016_workflow_form_ai.sql
ALTER TABLE workflow_execution_instances ADD COLUMN IF NOT EXISTS resource_snapshot jsonb NOT NULL DEFAULT '{}';

ALTER TABLE workflow_execution_outputs
 ADD COLUMN IF NOT EXISTS ai_suggestions jsonb NOT NULL DEFAULT '{}',
 ADD COLUMN IF NOT EXISTS suggestion_version bigint NOT NULL DEFAULT 1,
 ADD COLUMN IF NOT EXISTS source_run_id uuid,
 ADD COLUMN IF NOT EXISTS source_request_sequence bigint NOT NULL DEFAULT 0;

ALTER TABLE local_conversations ADD COLUMN IF NOT EXISTS workflow_step_id uuid REFERENCES workflow_execution_steps(id) ON DELETE RESTRICT;

CREATE UNIQUE INDEX IF NOT EXISTS ux_conversation_workflow_user ON local_conversations(workflow_step_id,user_id) WHERE workflow_step_id IS NOT NULL;

ALTER TABLE local_conversation_runs
 ADD COLUMN IF NOT EXISTS workflow_input_revision bigint,
 ADD COLUMN IF NOT EXISTS workflow_request_sequence bigint,
 ADD COLUMN IF NOT EXISTS workflow_projection_status varchar(16),
 ADD COLUMN IF NOT EXISTS workflow_projection_error text,
 ADD COLUMN IF NOT EXISTS workflow_projection_retry_at timestamptz;

DO $$ BEGIN
 IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname='ck_local_run_workflow_context' AND conrelid='local_conversation_runs'::regclass) THEN
  ALTER TABLE local_conversation_runs ADD CONSTRAINT ck_local_run_workflow_context CHECK (
   (workflow_input_revision IS NULL AND workflow_request_sequence IS NULL AND workflow_projection_status IS NULL)
   OR (workflow_input_revision IS NOT NULL AND workflow_input_revision >= 1 AND workflow_request_sequence IS NOT NULL AND workflow_request_sequence >= 1 AND workflow_projection_status IS NOT NULL AND workflow_projection_status IN ('PENDING','SUCCEEDED','NO_OUTPUT','FAILED','STALE'))
  );
 END IF;
END $$;

CREATE INDEX IF NOT EXISTS ix_workflow_run_projection ON local_conversation_runs(workflow_projection_retry_at,id) WHERE status='completed' AND workflow_projection_status='PENDING';

-- Queued cancellation competes with dispatch on the existing Run row lock.
-- Dispatched/running work continues; no conversation lock inversion is added.
CREATE OR REPLACE FUNCTION cancel_workflow_step_queue() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IS DISTINCT FROM OLD.status THEN
  UPDATE local_conversation_runs r SET status='cancelled',finished_at=now(),updated_at=now(),state_version=r.state_version+1,
   status_reason_code='workflow_step_closed',status_reason_message='Workflow 步骤已关闭'
  FROM local_conversations c WHERE r.conversation_id=c.id AND r.status='queued'
   AND ((TG_TABLE_NAME='workflow_execution_steps' AND c.workflow_step_id=NEW.id)
    OR (TG_TABLE_NAME='workflow_execution_instances' AND c.workflow_step_id IN (SELECT id FROM workflow_execution_steps WHERE instance_id=NEW.id)));
 END IF;
 RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS cancel_workflow_step_queue ON workflow_execution_steps;

CREATE TRIGGER cancel_workflow_step_queue AFTER UPDATE OF status ON workflow_execution_steps FOR EACH ROW WHEN (NEW.status='CONFIRMED') EXECUTE FUNCTION cancel_workflow_step_queue();

DROP TRIGGER IF EXISTS cancel_workflow_instance_queue ON workflow_execution_instances;

CREATE TRIGGER cancel_workflow_instance_queue AFTER UPDATE OF status ON workflow_execution_instances FOR EACH ROW WHEN (NEW.status='CANCELLED') EXECUTE FUNCTION cancel_workflow_step_queue();

-- Source baseline: apps/backend/sql/migrations/20261019_workflow_documents.sql
ALTER TABLE workflow_execution_outputs ADD COLUMN IF NOT EXISTS materials jsonb NOT NULL DEFAULT '[]';

ALTER TABLE workflow_execution_outputs ADD COLUMN IF NOT EXISTS material_version bigint NOT NULL DEFAULT 1;

ALTER TABLE workflow_execution_confirmations ADD COLUMN IF NOT EXISTS material_snapshot jsonb NOT NULL DEFAULT '[]';

-- Source baseline: apps/backend/sql/migrations/20261021_workflow_reprocess.sql
ALTER TABLE workflow_execution_confirmations DROP CONSTRAINT IF EXISTS workflow_execution_confirmations_step_id_input_revision_key;

CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id THEN RAISE EXCEPTION 'task workflow publication is immutable'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY')
  ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND NOT EXISTS (SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;

-- Completed-task reopening is guarded above; cancellation remains irreversible here.
CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 IF (lower(trim(OLD.status)) IN ('cancelled','skipped') AND NEW.status IS DISTINCT FROM OLD.status)
    OR (OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL)
    OR (NEW.status IS DISTINCT FROM OLD.status AND EXISTS (
      SELECT 1 FROM workflow_execution_instances WHERE work_item_id=NEW.id AND status='CANCELLED'
    )) THEN
  RAISE EXCEPTION 'cancelled workflow task cannot be reopened';
 END IF;
 IF lower(trim(NEW.status)) IN ('cancelled','skipped') OR NEW.deleted_at IS NOT NULL THEN
  UPDATE workflow_execution_instances
   SET status='CANCELLED', current_step_id=NULL, state_version=state_version+1, updated_at=now()
   WHERE work_item_id=NEW.id AND status IN ('NOT_STARTED','ACTIVE');
 END IF;
 RETURN NEW;
END $$;

-- Source baseline: apps/backend/sql/migrations/20261023_workflow_manual_completion.sql
CREATE TABLE IF NOT EXISTS workflow_manual_completions (
 id uuid PRIMARY KEY, work_item_id uuid NOT NULL REFERENCES work_items(id),
 publication_id uuid NOT NULL REFERENCES workflow_publications(id), actor_id uuid NOT NULL REFERENCES users(id),
 idempotency_key uuid NOT NULL, request_hash text NOT NULL, snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), UNIQUE(work_item_id,idempotency_key)
);

CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_publications p ON p.id=i.publication_id JOIN workflow_publications oldp ON oldp.id=OLD.workflow_publication_id
   WHERE i.work_item_id=NEW.id AND i.publication_id=NEW.workflow_publication_id AND i.status='ACTIVE' AND p.workflow_id=oldp.workflow_id AND p.version>oldp.version
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
  ) THEN RAISE EXCEPTION 'restart workflow before switching publication'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY')
  ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
    AND NOT EXISTS(SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) AND NOT (COALESCE(current_setting('app.workflow_manual_completion',true),'')=NEW.id::text AND EXISTS(SELECT 1 FROM workflow_manual_completions m WHERE m.work_item_id=NEW.id AND m.publication_id=NEW.workflow_publication_id)) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;

-- Source baseline: apps/backend/sql/migrations/20261023_workflow_multichat.sql
DROP INDEX IF EXISTS ux_conversation_workflow_user;

CREATE INDEX IF NOT EXISTS ix_conversation_workflow_user_status ON local_conversations(workflow_step_id,user_id,status,updated_at DESC,id DESC) WHERE workflow_step_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS workflow_conversation_operations (
 user_id uuid NOT NULL,
 client_request_id uuid NOT NULL,
 step_id uuid NOT NULL REFERENCES workflow_execution_steps(id),
 request_hash text NOT NULL,
 conversation_id uuid NOT NULL REFERENCES local_conversations(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,client_request_id)
);

-- Node confirmation does not cancel already submitted work. Keep the separate
-- instance CANCELLED trigger and its function intact.
DROP TRIGGER IF EXISTS cancel_workflow_step_queue ON workflow_execution_steps;

-- Source baseline: apps/backend/sql/migrations/20261023_workflow_restart_latest.sql
ALTER TABLE workflow_execution_instances ADD COLUMN IF NOT EXISTS publication_id uuid REFERENCES workflow_publications(id) ON DELETE RESTRICT;

ALTER TABLE workflow_execution_instances DROP CONSTRAINT IF EXISTS workflow_execution_instances_status_check;

ALTER TABLE workflow_execution_instances ADD CONSTRAINT workflow_execution_instances_status_check CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED','SUPERSEDED'));

CREATE OR REPLACE FUNCTION protect_task_workflow_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_TABLE_NAME='work_items' THEN
  IF OLD.workflow_publication_id IS NOT NULL AND NEW.workflow_publication_id IS DISTINCT FROM OLD.workflow_publication_id AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_publications p ON p.id=i.publication_id JOIN workflow_publications oldp ON oldp.id=OLD.workflow_publication_id
   WHERE i.work_item_id=NEW.id AND i.publication_id=NEW.workflow_publication_id AND i.status='ACTIVE' AND p.workflow_id=oldp.workflow_id AND p.version>oldp.version
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
  ) THEN RAISE EXCEPTION 'restart workflow before switching publication'; END IF;
  IF OLD.workflow_publication_id IS NOT NULL AND OLD.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT (
   NEW.status='in_progress' AND EXISTS(SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.instance_id=i.id WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY')
  ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
  IF NEW.workflow_publication_id IS NOT NULL AND NEW.status='completed' AND NEW.status IS DISTINCT FROM OLD.status AND NOT EXISTS (
   SELECT 1 FROM workflow_execution_instances i WHERE i.work_item_id=NEW.id AND i.status='COMPLETED'
    AND i.round_no=(SELECT max(round_no) FROM workflow_execution_instances WHERE work_item_id=NEW.id)
    AND NOT EXISTS(SELECT 1 FROM workflow_execution_steps s WHERE s.instance_id=i.id AND s.status<>'CONFIRMED')
  ) THEN RAISE EXCEPTION 'confirm workflow steps before completing task'; END IF;
  RETURN NEW;
 END IF;
 IF TG_OP='UPDATE' AND (NEW.graph IS DISTINCT FROM OLD.graph OR NEW.workflow_id IS DISTINCT FROM OLD.workflow_id OR NEW.version IS DISTINCT FROM OLD.version) THEN RAISE EXCEPTION 'workflow publication is immutable'; END IF;
 RETURN NEW;
END $$;

CREATE OR REPLACE FUNCTION protect_workflow_round_publication() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.publication_id IS NOT NULL AND NEW.publication_id IS DISTINCT FROM OLD.publication_id THEN RAISE EXCEPTION 'execution round publication is immutable'; END IF;
 IF OLD.status='SUPERSEDED' AND NEW.status<>'SUPERSEDED' THEN RAISE EXCEPTION 'historical execution is read only'; END IF;
 RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS protect_workflow_round_publication ON workflow_execution_instances;

CREATE TRIGGER protect_workflow_round_publication BEFORE UPDATE ON workflow_execution_instances FOR EACH ROW EXECUTE FUNCTION protect_workflow_round_publication();

-- Source baseline: apps/backend/sql/migrations/20261028_workflow_manual_reopen.sql
-- Compatibility only: undo the abandoned manual-completion status if the earlier script was applied.
ALTER TABLE workflow_execution_instances DROP CONSTRAINT IF EXISTS workflow_execution_instances_status_check;

ALTER TABLE workflow_execution_instances ADD CONSTRAINT workflow_execution_instances_status_check
 CHECK(status IN ('NOT_STARTED','ACTIVE','COMPLETED','CANCELLED','SUPERSEDED'));

CREATE OR REPLACE FUNCTION close_cancelled_task_workflow() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE reopening boolean;
BEGIN
 IF NEW.workflow_publication_id IS NULL THEN RETURN NEW; END IF;
 reopening := NEW.status='in_progress' AND NEW.deleted_at IS NULL
  AND COALESCE(current_setting('app.workflow_reopen',true),'')=NEW.id::text
  AND EXISTS (
   SELECT 1 FROM workflow_execution_instances i JOIN workflow_execution_steps s ON s.id=i.current_step_id AND s.instance_id=i.id
   WHERE i.work_item_id=NEW.id AND i.status='ACTIVE' AND s.status='READY'
    AND i.round_no=(SELECT max(r.round_no) FROM workflow_execution_instances r WHERE r.work_item_id=NEW.id)
  );
 IF OLD.deleted_at IS NOT NULL AND NEW.deleted_at IS NULL THEN
  RAISE EXCEPTION 'deleted workflow task cannot be reopened';
 END IF;
 IF NEW.status IS DISTINCT FROM OLD.status AND NOT reopening AND (
  lower(trim(OLD.status)) IN ('cancelled','skipped') OR EXISTS (
   SELECT 1 FROM workflow_execution_instances WHERE work_item_id=NEW.id AND status='CANCELLED'
  )
 ) THEN RAISE EXCEPTION 'reopen a workflow node before reopening task'; END IF;
 IF lower(trim(NEW.status)) IN ('cancelled','skipped') OR NEW.deleted_at IS NOT NULL THEN
  UPDATE workflow_execution_instances SET status='CANCELLED', current_step_id=NULL,
   state_version=state_version+1, updated_at=now()
   WHERE work_item_id=NEW.id AND status IN ('NOT_STARTED','ACTIVE');
 END IF;
 RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS close_cancelled_task_workflow ON work_items;

CREATE TRIGGER close_cancelled_task_workflow AFTER UPDATE OF status,deleted_at ON work_items
 FOR EACH ROW EXECUTE FUNCTION close_cancelled_task_workflow();

-- Restore the original queue rule if the abandoned script changed it.
DO $$ BEGIN
 IF to_regprocedure('cancel_workflow_step_queue()') IS NOT NULL THEN
  DROP TRIGGER IF EXISTS cancel_workflow_instance_queue ON workflow_execution_instances;
  CREATE TRIGGER cancel_workflow_instance_queue AFTER UPDATE OF status ON workflow_execution_instances
   FOR EACH ROW WHEN (NEW.status='CANCELLED') EXECUTE FUNCTION cancel_workflow_step_queue();
 END IF;
END $$;


-- ===========================================================================
-- 8. Query Views, Navigation & Workbench
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_query_view_management.sql
-- View organization is separate from the real business hierarchy and work-item data.
CREATE TABLE IF NOT EXISTS public.query_view_folders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id uuid NOT NULL REFERENCES public.spaces(id),
    business_id uuid NOT NULL REFERENCES public.business(id),
    parent_id uuid NULL REFERENCES public.query_view_folders(id),
    name varchar(20) NOT NULL CHECK (length(trim(name)) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_root
    ON public.query_view_folders(space_id,business_id) WHERE parent_id IS NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_name
    ON public.query_view_folders(space_id,COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid),name)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.query_view_settings (
    view_id uuid PRIMARY KEY REFERENCES public.query_views(id),
    folder_id uuid NULL REFERENCES public.query_view_folders(id),
    settings jsonb NOT NULL DEFAULT '{}'::jsonb,
    revision bigint NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_query_view_settings_folder ON public.query_view_settings(folder_id);

CREATE TABLE IF NOT EXISTS public.query_view_favorites (
    user_id uuid NOT NULL REFERENCES public.users(id),
    kind varchar(8) NOT NULL CHECK (kind IN ('view','folder')),
    target_id uuid NOT NULL,
    PRIMARY KEY (user_id,kind,target_id)
);

-- Source baseline: apps/backend/sql/migrations/add_query_view_folder_scopes.sql
ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS scope varchar(8) NOT NULL DEFAULT 'space';

ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS owner_id uuid REFERENCES public.users(id);

ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS read_user_ids jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS write_user_ids jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE public.query_view_folders ALTER COLUMN business_id DROP NOT NULL;

DROP INDEX IF EXISTS public.uq_query_view_folder_root;

DROP INDEX IF EXISTS public.uq_query_view_folder_name;

CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_root ON public.query_view_folders(space_id,business_id)
    WHERE scope='space' AND business_id IS NOT NULL AND parent_id IS NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_scope_name ON public.query_view_folders
    (space_id, scope, COALESCE(owner_id,'00000000-0000-0000-0000-000000000000'::uuid), COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid), name)
    WHERE deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/add_query_view_quick_filters.sql
-- 视图快捷筛选（子筛选）：挂在 query_views 下，权限继承主视图
CREATE TABLE IF NOT EXISTS public.query_view_quick_filters (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    view_id       uuid NOT NULL REFERENCES public.query_views(id),
    name          varchar(128) NOT NULL,
    combine_logic varchar(8) NOT NULL DEFAULT 'AND'
                  CHECK (combine_logic IN ('AND', 'OR')),
    filter        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by    uuid NOT NULL REFERENCES public.users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz NULL
);

CREATE INDEX IF NOT EXISTS idx_qvq_view_id_active
    ON public.query_view_quick_filters (view_id)
    WHERE deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/add_navigation_favorites.sql
CREATE TABLE IF NOT EXISTS public.navigation_favorites (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    target_type VARCHAR(40) NOT NULL,
    target_id VARCHAR(128),
    page_key VARCHAR(128),
    space_id UUID,
    title_snapshot VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_used_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_navigation_favorites_user
        FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_navigation_favorites_space
        FOREIGN KEY (space_id) REFERENCES public.spaces(id) ON DELETE CASCADE,
    CONSTRAINT ck_navigation_favorites_target
        CHECK (NULLIF(target_id, '') IS NOT NULL OR NULLIF(page_key, '') IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_navigation_favorites_target
    ON public.navigation_favorites (
        user_id,
        target_type,
        COALESCE(target_id, ''),
        COALESCE(page_key, ''),
        COALESCE(space_id::TEXT, '')
    );

CREATE INDEX IF NOT EXISTS idx_navigation_favorites_user_last_used
    ON public.navigation_favorites (user_id, last_used_at DESC);

-- Source baseline: apps/backend/sql/migrations/add_workbench_onboarding.sql
-- REQ-14294. Apply before deploying the new frontend/backend. Additive and rerunnable.
-- A row records completion; absence means the user has not completed this version.
CREATE TABLE IF NOT EXISTS user_workbench_onboarding (
    user_id UUID NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    completed_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, version)
);

-- Source baseline: apps/backend/sql/migrations/add_workbench_message_reads.sql
CREATE TABLE IF NOT EXISTS public.workbench_message_reads (
    user_id UUID NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    comment_id UUID NOT NULL REFERENCES public.requirement_comments(id) ON DELETE CASCADE,
    read_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, comment_id)
);

CREATE INDEX IF NOT EXISTS idx_workbench_message_reads_comment_id
    ON public.workbench_message_reads (comment_id);

CREATE INDEX IF NOT EXISTS idx_work_items_workbench_board
    ON public.work_items (assignee_user_id, status, completed_at)
    WHERE deleted_at IS NULL AND status <> 'skipped';

CREATE INDEX IF NOT EXISTS idx_task_artifacts_workbench_final
    ON public.task_artifacts (work_item_id, updated_at DESC)
    WHERE deleted_at IS NULL AND status = 'ACTIVE' AND artifact_type = 'FINAL';


-- ===========================================================================
-- 9. Multica integration, Task urges/progress, Collaboration & Context Sync
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_multica_integration.sql
-- REQ-1490 Codrive -> Mutica integration. No foreign keys: the remote
-- service and historical work items may outlive either local record.
CREATE TABLE IF NOT EXISTS user_integration_credentials (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL,
    provider VARCHAR(32) NOT NULL,
    endpoint_profile VARCHAR(128) NOT NULL,
    secret_ciphertext TEXT,
    token_fingerprint VARCHAR(64) NOT NULL,
    status VARCHAR(32) NOT NULL,
    last_verified_at TIMESTAMPTZ,
    last_error_code VARCHAR(128),
    aicp_mcp_credential_id UUID,
    aicp_mcp_credential_name VARCHAR(128),
    aicp_mcp_credential_user_id UUID,
    aicp_mcp_credential TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX IF NOT EXISTS user_integration_credentials_current_idx
    ON user_integration_credentials(user_id, provider, endpoint_profile);

ALTER TABLE user_integration_credentials
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_id UUID,
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_name VARCHAR(128),
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential_user_id UUID,
    ADD COLUMN IF NOT EXISTS aicp_mcp_credential TEXT;

CREATE TABLE IF NOT EXISTS work_item_multica_bindings (
    id UUID PRIMARY KEY,
    work_item_id UUID NOT NULL UNIQUE,
    requirement_node_id UUID NOT NULL,
    endpoint_profile VARCHAR(128) NOT NULL,
    workspace_id UUID NOT NULL,
    workspace_slug VARCHAR(255) NOT NULL,
    project_id UUID,
    agent_id UUID NOT NULL,
    remote_issue_id UUID,
    remote_identifier VARCHAR(128),
    remote_issue_url TEXT,
    initial_status VARCHAR(32) NOT NULL,
    state VARCHAR(32) NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    request_id UUID NOT NULL,
    last_error_code VARCHAR(128),
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

ALTER TABLE work_item_multica_bindings
    ADD COLUMN IF NOT EXISTS metadata JSONB NOT NULL DEFAULT '{}'::jsonb;

CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_remote_idx
    ON work_item_multica_bindings(endpoint_profile, remote_issue_id)
    WHERE remote_issue_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_webhook_idx
    ON work_item_multica_bindings(endpoint_profile, workspace_id, remote_identifier)
    WHERE remote_identifier IS NOT NULL AND state = 'bound';

-- Source baseline: apps/backend/sql/migrations/add_mission_multica_bindings.sql
ALTER TABLE work_item_multica_bindings
    ADD COLUMN IF NOT EXISTS mission_id UUID,
    ALTER COLUMN work_item_id DROP NOT NULL,
    ALTER COLUMN requirement_node_id DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_mission_idx
    ON work_item_multica_bindings(mission_id);

DO $$ BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
        WHERE conname = 'multica_binding_target_check'
          AND conrelid = 'work_item_multica_bindings'::regclass) THEN
        ALTER TABLE work_item_multica_bindings ADD CONSTRAINT multica_binding_target_check CHECK (
            (work_item_id IS NOT NULL AND requirement_node_id IS NOT NULL AND mission_id IS NULL)
            OR (mission_id IS NOT NULL AND work_item_id IS NULL AND requirement_node_id IS NULL)
        );
    END IF;
END $$;

-- Source baseline: apps/backend/sql/migrations/add_bug_multica_bindings.sql
ALTER TABLE work_item_multica_bindings ADD COLUMN IF NOT EXISTS bug_id UUID;

ALTER TABLE work_item_multica_bindings DROP CONSTRAINT IF EXISTS multica_binding_target_check;

ALTER TABLE work_item_multica_bindings ADD CONSTRAINT multica_binding_target_check CHECK (
    num_nonnulls(work_item_id, mission_id, bug_id) = 1
    AND (work_item_id IS NULL) = (requirement_node_id IS NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS work_item_multica_bindings_bug_idx
    ON work_item_multica_bindings(bug_id) WHERE bug_id IS NOT NULL;

-- Source baseline: apps/backend/sql/migrations/20261111_task_urges.sql
CREATE TABLE IF NOT EXISTS task_urges (
    id uuid PRIMARY KEY,
    work_item_id uuid NOT NULL,
    requirement_id uuid NOT NULL,
    operator_user_id uuid NOT NULL,
    recipient_user_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at timestamptz,
    lark_message_id text,
    delivery_status text NOT NULL DEFAULT 'pending',
    delivery_error text,
    delivered_at timestamptz
);

CREATE INDEX IF NOT EXISTS idx_task_urges_recipient_created
    ON task_urges (recipient_user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_task_urges_requirement
    ON task_urges (requirement_id);

-- Source baseline: apps/backend/sql/migrations/add_task_progress_engine.sql
CREATE TABLE IF NOT EXISTS public.task_progress_current (
    work_item_id UUID PRIMARY KEY REFERENCES public.work_items(id),
    workspace_id UUID NOT NULL,
    requirement_id UUID,
    engine_generation BIGINT NOT NULL,
    result_id UUID NOT NULL UNIQUE,
    calculation_id TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    rule_id TEXT NOT NULL,
    result_type TEXT NOT NULL,
    urgency TEXT NOT NULL CHECK (urgency IN ('RED', 'YELLOW', 'GREEN', 'NONE')),
    next_handler_user_id UUID NOT NULL,
    action_required BOOLEAN NOT NULL,
    action_code TEXT NOT NULL,
    action_text TEXT NOT NULL,
    reason_text TEXT NOT NULL,
    semantic_hash TEXT NOT NULL,
    calculation_state TEXT NOT NULL,
    context_completeness TEXT NOT NULL,
    ai_result_id UUID,
    ai_job_id UUID,
    ai_attempt_id UUID,
    ai_plugin_status TEXT NOT NULL,
    trigger_type TEXT NOT NULL,
    trigger_local_date DATE,
    evaluated_at TIMESTAMPTZ NOT NULL,
    abee_should_write BOOLEAN NOT NULL DEFAULT FALSE,
    abee_reason TEXT NOT NULL DEFAULT '',
    abee_projection_status TEXT NOT NULL DEFAULT 'NOT_REQUIRED',
    abee_comment_id TEXT,
    abee_locatable BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_progress_current_workbench
    ON public.task_progress_current (next_handler_user_id, action_required DESC, urgency, evaluated_at DESC);

CREATE TABLE IF NOT EXISTS public.task_progress_result_history (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    requirement_id UUID,
    calculation_id TEXT NOT NULL UNIQUE,
    request_hash TEXT NOT NULL,
    engine_generation BIGINT NOT NULL,
    context_fetched_at TIMESTAMPTZ NOT NULL,
    trigger_type TEXT NOT NULL,
    trigger_operation TEXT NOT NULL DEFAULT '',
    trigger_local_date DATE,
    rule_version TEXT NOT NULL,
    result_json JSONB NOT NULL,
    ai_indicators_snapshot JSONB,
    ai_result_id UUID,
    ai_job_id UUID,
    ai_attempt_id UUID,
    ai_plugin_status TEXT NOT NULL,
    context_completeness TEXT NOT NULL,
    should_write_abee_comment BOOLEAN NOT NULL DEFAULT FALSE,
    abee_comment_reason TEXT NOT NULL DEFAULT '',
    semantic_hash TEXT NOT NULL,
    evaluated_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (work_item_id, engine_generation)
);

CREATE INDEX IF NOT EXISTS idx_task_progress_history_daily
    ON public.task_progress_result_history (work_item_id, trigger_type, trigger_local_date);

CREATE UNIQUE INDEX IF NOT EXISTS uniq_task_progress_history_daily
    ON public.task_progress_result_history (work_item_id, trigger_local_date)
    WHERE trigger_type = 'DAILY_SCAN';

CREATE TABLE IF NOT EXISTS public.task_progress_feedback (
    comment_id TEXT NOT NULL,
    user_id UUID NOT NULL,
    value TEXT NOT NULL CHECK (value IN ('AGREE', 'DISAGREE')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (comment_id, user_id)
);

CREATE TABLE IF NOT EXISTS public.task_progress_trigger_outbox (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL,
    work_item_id UUID NOT NULL REFERENCES public.work_items(id),
    event_payload JSONB NOT NULL,
    traceparent TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL DEFAULT 'PENDING',
    attempts INTEGER NOT NULL DEFAULT 0,
    available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    locked_by TEXT,
    locked_until TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_progress_trigger_outbox_claim
    ON public.task_progress_trigger_outbox (state, available_at, created_at);

-- Source baseline: scripts/sql/V030__collaboration_assessment.sql
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS public.collaboration_completion_events (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  requirement_id UUID NOT NULL,
  source_work_item_id UUID NOT NULL,
  source_completion_version TEXT NOT NULL,
  source_artifact_id UUID,
  source_artifact_checksum TEXT NOT NULL DEFAULT '',
  source_content_hash TEXT NOT NULL DEFAULT '',
  collaboration_unit_id TEXT NOT NULL DEFAULT '',
  collaboration_cycle_id TEXT NOT NULL DEFAULT '',
  collaboration_round_id TEXT NOT NULL DEFAULT '',
  collaboration_snapshot JSONB NOT NULL DEFAULT '{}',
  old_status TEXT NOT NULL,
  new_status TEXT NOT NULL,
  event_id UUID NOT NULL UNIQUE,
  actor_user_id TEXT NOT NULL DEFAULT '',
  occurred_at TIMESTAMPTZ NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (old_status <> new_status),
  CHECK (new_status = 'completed')
);

CREATE INDEX IF NOT EXISTS idx_collaboration_completion_events_requirement
  ON public.collaboration_completion_events(requirement_id, occurred_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_collaboration_completion_events_source_version
  ON public.collaboration_completion_events(source_work_item_id, source_completion_version);

CREATE TABLE IF NOT EXISTS public.collaboration_notification_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  completion_event_id UUID NOT NULL
    REFERENCES public.collaboration_completion_events(id),
  requirement_id UUID NOT NULL,
  rule_code TEXT NOT NULL,
  target_config_key TEXT NOT NULL,
  message_payload JSONB NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  attempt_count INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  locked_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(completion_event_id, rule_code),
  CHECK (status IN ('pending', 'sending', 'succeeded', 'retry_wait', 'failed_final'))
);

CREATE INDEX IF NOT EXISTS idx_collaboration_notification_tasks_dispatch
  ON public.collaboration_notification_tasks(status, next_attempt_at, id);

CREATE INDEX IF NOT EXISTS idx_collaboration_notification_tasks_requirement
  ON public.collaboration_notification_tasks(requirement_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.collaboration_notification_attempts (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  notification_task_id UUID NOT NULL
    REFERENCES public.collaboration_notification_tasks(id),
  attempt_no INT NOT NULL,
  request_hash TEXT NOT NULL DEFAULT '',
  response_status INT NOT NULL DEFAULT 0,
  response_body_hash TEXT NOT NULL DEFAULT '',
  error_message TEXT NOT NULL DEFAULT '',
  trace_id TEXT NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  finished_at TIMESTAMPTZ,
  UNIQUE(notification_task_id, attempt_no)
);

CREATE TABLE IF NOT EXISTS public.collaboration_assessment_jobs (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  requirement_id UUID NOT NULL,
  source_work_item_id UUID NOT NULL,
  review_work_item_id UUID NOT NULL,
  source_completion_version TEXT NOT NULL,
  source_artifact_id UUID,
  source_artifact_checksum TEXT NOT NULL DEFAULT '',
  source_content_hash TEXT NOT NULL DEFAULT '',
  unit_id TEXT NOT NULL DEFAULT '',
  cycle_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'pending',
  attempt_count INT NOT NULL DEFAULT 0,
  available_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  locked_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL DEFAULT '{}',
  trace_id TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (status IN ('pending', 'processing', 'succeeded', 'failed'))
);

CREATE TABLE IF NOT EXISTS public.collaboration_assessment_notification_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  unit_id TEXT NOT NULL,
  cycle_id TEXT NOT NULL,
  round_id TEXT NOT NULL,
  recipient_user_id TEXT NOT NULL,
  recipient_receive_id TEXT NOT NULL,
  recipient_receive_id_type TEXT NOT NULL,
  message_payload JSONB NOT NULL,
  status TEXT NOT NULL DEFAULT 'claimed',
  sent_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(unit_id, cycle_id, round_id, recipient_user_id),
  CHECK (status IN ('claimed', 'sent', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_collaboration_assessment_notification_tasks_unit
  ON public.collaboration_assessment_notification_tasks(unit_id, cycle_id, round_id);

CREATE INDEX IF NOT EXISTS idx_collaboration_assessment_jobs_dispatch
  ON public.collaboration_assessment_jobs(status, available_at, id);

-- Source baseline: scripts/sql/V032__collaboration_assessment_notification_idempotency.sql
CREATE TABLE IF NOT EXISTS public.collaboration_assessment_notification_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  unit_id TEXT NOT NULL,
  cycle_id TEXT NOT NULL,
  round_id TEXT NOT NULL,
  recipient_user_id TEXT NOT NULL,
  recipient_receive_id TEXT NOT NULL,
  recipient_receive_id_type TEXT NOT NULL,
  message_payload JSONB NOT NULL,
  status TEXT NOT NULL DEFAULT 'claimed',
  sent_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  UNIQUE(unit_id, cycle_id, round_id, recipient_user_id),
  CHECK (status IN ('claimed', 'sent', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_collaboration_assessment_notification_tasks_unit
  ON public.collaboration_assessment_notification_tasks(unit_id, cycle_id, round_id);

-- Source baseline: apps/backend/sql/migrations/add_context_sync_kafka_outbox.sql
CREATE TABLE IF NOT EXISTS public.context_sync_publish_jobs (
    object_type     VARCHAR(32)  NOT NULL,
    object_id       TEXT         NOT NULL,
    event_id        UUID         NOT NULL DEFAULT gen_random_uuid(),
    occurred_at     TIMESTAMPTZ  NOT NULL DEFAULT now(),
    generation      BIGINT       NOT NULL DEFAULT 1,
    status          VARCHAR(16)  NOT NULL DEFAULT 'PENDING',
    attempts        INTEGER      NOT NULL DEFAULT 0,
    available_at    TIMESTAMPTZ  NOT NULL DEFAULT now(),
    locked_until    TIMESTAMPTZ,
    last_error_code VARCHAR(160) NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ  NOT NULL DEFAULT now(),
    PRIMARY KEY (object_type, object_id),
    CONSTRAINT chk_context_sync_publish_object_type
        CHECK (object_type IN ('task_artifact', 'requirement_asset')),
    CONSTRAINT chk_context_sync_publish_status
        CHECK (status IN ('PENDING', 'PROCESSING')),
    CONSTRAINT chk_context_sync_publish_generation CHECK (generation > 0),
    CONSTRAINT chk_context_sync_publish_attempts CHECK (attempts >= 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_context_sync_publish_jobs_event_id
    ON public.context_sync_publish_jobs(event_id);

CREATE INDEX IF NOT EXISTS idx_context_sync_publish_jobs_due
    ON public.context_sync_publish_jobs(status, available_at, updated_at);


-- ===========================================================================
-- 10. Resource Pool
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/20260930_resource_pool_foundation.sql
-- Consolidated resource-pool schema, migrations, and role inventory report.
-- Execute with psql. The report precedes USER_ROLES so it captures conflicts before consolidation.

-- BEGIN SECTION: FOUNDATION
-- REQ-5211 Epic 1: resource-pool database foundation.
-- The migration is intentionally idempotent. It creates no legacy permission
-- grants and does not mutate users, role assignments, or space_business. It
-- only seeds the PRD fallback role when that exact role key is absent.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS public.business_modules (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    UUID NOT NULL REFERENCES public.spaces(id) ON DELETE CASCADE,
    business_id UUID NOT NULL REFERENCES public.business(id) ON DELETE CASCADE,
    name        VARCHAR(40) NOT NULL,
    description VARCHAR(200) NOT NULL DEFAULT '',
    status      VARCHAR(16) NOT NULL DEFAULT 'ACTIVE',
    version     BIGINT NOT NULL DEFAULT 1,
    deleted_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  UUID REFERENCES public.users(id),
    CONSTRAINT ck_business_modules_name CHECK (length(btrim(name)) > 0),
    CONSTRAINT ck_business_modules_status CHECK (status IN ('ACTIVE', 'INACTIVE')),
    CONSTRAINT ck_business_modules_version CHECK (version > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_business_modules_name_active
    ON public.business_modules (space_id, business_id, lower(name))
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_business_modules_business
    ON public.business_modules (space_id, business_id, status)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.resource_pool_sync_runs (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    trigger       VARCHAR(16) NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'queued',
    scheduled_day DATE NOT NULL DEFAULT CURRENT_DATE,
    started_at    TIMESTAMPTZ,
    completed_at  TIMESTAMPTZ,
    added_count   INT NOT NULL DEFAULT 0,
    removed_count INT NOT NULL DEFAULT 0,
    error_code    VARCHAR(64),
    error_message TEXT,
    snapshot_hash VARCHAR(128),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT ck_resource_pool_sync_runs_trigger CHECK (trigger IN ('scheduled', 'manual')),
    CONSTRAINT ck_resource_pool_sync_runs_status CHECK (status IN ('queued', 'running', 'succeeded', 'failed')),
    CONSTRAINT ck_resource_pool_sync_runs_counts CHECK (added_count >= 0 AND removed_count >= 0),
    CONSTRAINT ck_resource_pool_sync_runs_times CHECK (completed_at IS NULL OR started_at IS NOT NULL)
);

ALTER TABLE public.resource_pool_sync_runs
    ADD COLUMN IF NOT EXISTS scheduled_day DATE;

ALTER TABLE public.resource_pool_sync_runs
    ALTER COLUMN scheduled_day SET DEFAULT CURRENT_DATE,
    ALTER COLUMN scheduled_day SET NOT NULL;

-- Failed scheduled runs do not reserve their business day, allowing retries.
DROP INDEX IF EXISTS public.uq_resource_pool_sync_runs_scheduled_day;

CREATE UNIQUE INDEX IF NOT EXISTS uq_resource_pool_sync_runs_scheduled_day
    ON public.resource_pool_sync_runs (scheduled_day)
    WHERE trigger = 'scheduled' AND status IN ('queued', 'running', 'succeeded');

CREATE INDEX IF NOT EXISTS idx_resource_pool_sync_runs_status_created
    ON public.resource_pool_sync_runs (status, created_at DESC);

CREATE TABLE IF NOT EXISTS public.resource_pool_profiles (
    user_id            UUID PRIMARY KEY REFERENCES public.users(id) ON DELETE CASCADE,
    lark_user_id       VARCHAR(128),
    lark_tenant_id     VARCHAR(128),
    in_sync_scope      BOOLEAN NOT NULL DEFAULT false,
    employment_status  VARCHAR(32) NOT NULL DEFAULT 'ACTIVE',
    is_owner           BOOLEAN NOT NULL DEFAULT false,
    module_id          UUID,
    version            BIGINT NOT NULL DEFAULT 1,
    last_seen_sync_id  UUID,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by         UUID REFERENCES public.users(id),
    CONSTRAINT ck_resource_pool_profiles_employment_status CHECK (employment_status IN ('ACTIVE', 'INACTIVE')),
    CONSTRAINT ck_resource_pool_profiles_version CHECK (version > 0)
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_resource_pool_profiles_lark_identity
    ON public.resource_pool_profiles (lark_tenant_id, lark_user_id)
    WHERE lark_tenant_id IS NOT NULL AND lark_user_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_resource_pool_profiles_scope_status
    ON public.resource_pool_profiles (in_sync_scope, employment_status);

CREATE INDEX IF NOT EXISTS idx_resource_pool_profiles_module
    ON public.resource_pool_profiles (module_id)
    WHERE module_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.resource_pool_businesses (
    user_id     UUID NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    space_id    UUID NOT NULL REFERENCES public.spaces(id) ON DELETE CASCADE,
    business_id UUID NOT NULL REFERENCES public.business(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  UUID REFERENCES public.users(id),
    PRIMARY KEY (user_id, space_id, business_id)
);

CREATE INDEX IF NOT EXISTS idx_resource_pool_businesses_space_business
    ON public.resource_pool_businesses (space_id, business_id);

CREATE INDEX IF NOT EXISTS idx_resource_pool_businesses_business
    ON public.resource_pool_businesses (business_id);

CREATE INDEX IF NOT EXISTS idx_resource_pool_businesses_user
    ON public.resource_pool_businesses (user_id);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'fk_resource_pool_profiles_module'
          AND conrelid = 'public.resource_pool_profiles'::regclass
    ) THEN
        ALTER TABLE public.resource_pool_profiles
            ADD CONSTRAINT fk_resource_pool_profiles_module
            FOREIGN KEY (module_id) REFERENCES public.business_modules(id) ON DELETE SET NULL;
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'fk_resource_pool_profiles_sync_run'
          AND conrelid = 'public.resource_pool_profiles'::regclass
    ) THEN
        ALTER TABLE public.resource_pool_profiles
            ADD CONSTRAINT fk_resource_pool_profiles_sync_run
            FOREIGN KEY (last_seen_sync_id) REFERENCES public.resource_pool_sync_runs(id) ON DELETE SET NULL;
    END IF;
END $$;

-- Install the lower-case sync checks after normalizing any rows from the old
-- draft. Named checks make future migrations and contract tests inspectable.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_resource_pool_sync_runs_trigger'
          AND conrelid = 'public.resource_pool_sync_runs'::regclass
    ) THEN
        ALTER TABLE public.resource_pool_sync_runs
            ADD CONSTRAINT ck_resource_pool_sync_runs_trigger
            CHECK (trigger IN ('scheduled', 'manual'));
    END IF;
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'ck_resource_pool_sync_runs_status'
          AND conrelid = 'public.resource_pool_sync_runs'::regclass
    ) THEN
        ALTER TABLE public.resource_pool_sync_runs
            ADD CONSTRAINT ck_resource_pool_sync_runs_status
            CHECK (status IN ('queued', 'running', 'succeeded', 'failed'));
    END IF;
END $$;

-- END SECTION: FOUNDATION

-- BEGIN SECTION: MULTIPLE_MODULES
-- Allow each resource-pool person to be assigned modules from multiple bound business lines.
CREATE TABLE IF NOT EXISTS public.resource_pool_profile_modules (
    user_id     UUID NOT NULL REFERENCES public.resource_pool_profiles(user_id) ON DELETE CASCADE,
    module_id   UUID NOT NULL REFERENCES public.business_modules(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  UUID REFERENCES public.users(id),
    PRIMARY KEY (user_id, module_id),
    CONSTRAINT ck_resource_pool_profile_modules_position CHECK (position >= 0)
);

CREATE INDEX IF NOT EXISTS idx_resource_pool_profile_modules_module
    ON public.resource_pool_profile_modules (module_id, user_id);

-- Source baseline: apps/backend/sql/migrations/20261014_resource_pool_business_owners.sql
CREATE TABLE IF NOT EXISTS public.resource_pool_business_owners (
    user_id     UUID NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
    business_id UUID NOT NULL REFERENCES public.business(id) ON DELETE CASCADE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by  UUID REFERENCES public.users(id),
    PRIMARY KEY (user_id, business_id)
);

CREATE INDEX IF NOT EXISTS idx_resource_pool_business_owners_business
    ON public.resource_pool_business_owners (business_id);

ALTER TABLE public.resource_pool_businesses DROP COLUMN IF EXISTS is_owner;

-- Source baseline: apps/backend/sql/migrations/20261026_resource_pool_lark_open_id.sql
-- Directory sync receives both Lark user_id and open_id. lark_user_id stays
-- the stable personnel key; lark_open_id keeps the ou_ value used to open a chat.
ALTER TABLE public.resource_pool_profiles
    ADD COLUMN IF NOT EXISTS lark_open_id VARCHAR(128);


-- ===========================================================================
-- 11. Vibe Share
-- ===========================================================================


-- Source baseline: apps/backend/sql/migrations/add_vibe_share.sql
CREATE TABLE IF NOT EXISTS public.vibe_share_topics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id UUID NULL REFERENCES public.spaces(id),
    title VARCHAR(100) NOT NULL,
    function_key VARCHAR(32) NULL,
    share_category VARCHAR(32) NULL,
    duration_minutes INTEGER NOT NULL DEFAULT 20,
    share_date DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    is_codrive_integrated BOOLEAN NOT NULL DEFAULT FALSE,
    is_delivered BOOLEAN NOT NULL DEFAULT FALSE,
    needs_follow_up BOOLEAN NOT NULL DEFAULT FALSE,
    is_visible BOOLEAN NOT NULL DEFAULT TRUE,
    created_by UUID NOT NULL,
    updated_by UUID NOT NULL,
    version BIGINT NOT NULL DEFAULT 1,
    submitted_at TIMESTAMPTZ NULL,
    archived_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_vibe_share_topic_title_not_blank CHECK (length(btrim(title)) > 0),
    CONSTRAINT ck_vibe_share_topic_duration_positive CHECK (duration_minutes > 0),
    CONSTRAINT ck_vibe_share_topic_status CHECK (status IN ('draft', 'submitted', 'archived')),
    CONSTRAINT ck_vibe_share_topic_category CHECK (share_category IS NULL OR share_category IN ('internal_efficiency', 'ai_product', 'codrive'))
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_space_date
    ON public.vibe_share_topics (space_id, share_date DESC, created_at DESC, id);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_space_visible
    ON public.vibe_share_topics (space_id, is_visible, share_date DESC, created_at DESC, id);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_date
    ON public.vibe_share_topics (space_id, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_function_date
    ON public.vibe_share_topics (space_id, function_key, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_public_category_date
    ON public.vibe_share_topics (space_id, share_category, share_date DESC, created_at DESC, id)
    WHERE status = 'submitted' AND is_visible = TRUE;

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_creator
    ON public.vibe_share_topics (space_id, created_by, status, updated_at DESC, id);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_title_trgm
    ON public.vibe_share_topics USING gin (lower(title) gin_trgm_ops)
    WHERE status <> 'archived';

CREATE TABLE IF NOT EXISTS public.vibe_share_topic_users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    user_id UUID NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    sort_order INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (topic_id, sort_order),
    UNIQUE (topic_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_topic
    ON public.vibe_share_topic_users (topic_id, sort_order);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_user_topic
    ON public.vibe_share_topic_users (user_id, topic_id);

CREATE INDEX IF NOT EXISTS idx_vibe_share_topic_users_display_name_trgm
    ON public.vibe_share_topic_users USING gin (lower(display_name) gin_trgm_ops);

CREATE TABLE IF NOT EXISTS public.vibe_share_materials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    material_url TEXT NULL,
    description TEXT NULL,
    parsed_title TEXT NULL,
    provider VARCHAR(32) NOT NULL DEFAULT 'unknown',
    title_status VARCHAR(24) NOT NULL DEFAULT 'pending',
    parse_error_code VARCHAR(64) NULL,
    parsed_at TIMESTAMPTZ NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT ck_vibe_share_material_has_content CHECK (
        NULLIF(btrim(material_url), '') IS NOT NULL OR NULLIF(btrim(description), '') IS NOT NULL
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_material_topic
    ON public.vibe_share_materials (topic_id);

CREATE TABLE IF NOT EXISTS public.vibe_share_attachments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    storage_object_id UUID NULL,
    file_name TEXT NOT NULL,
    content_type VARCHAR(128) NOT NULL,
    size_bytes BIGINT NOT NULL,
    object_key TEXT NOT NULL,
    upload_status VARCHAR(24) NOT NULL DEFAULT 'pending',
    failure_code VARCHAR(64) NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    deleted_at TIMESTAMPTZ NULL,
    CONSTRAINT ck_vibe_share_attachment_size CHECK (size_bytes > 0 AND size_bytes <= 52428800),
    CONSTRAINT ck_vibe_share_attachment_status CHECK (upload_status IN ('pending', 'ready', 'failed', 'deleted'))
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_topic
    ON public.vibe_share_attachments (topic_id, upload_status, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_storage_object
    ON public.vibe_share_attachments (storage_object_id)
    WHERE storage_object_id IS NOT NULL AND deleted_at IS NULL;

-- Ready attachments must always point at the durable storage metadata row and key.
ALTER TABLE public.vibe_share_attachments
    DROP CONSTRAINT IF EXISTS ck_vibe_share_attachment_ready_storage;

ALTER TABLE public.vibe_share_attachments
    ADD CONSTRAINT ck_vibe_share_attachment_ready_storage CHECK (
        upload_status <> 'ready' OR (storage_object_id IS NOT NULL AND NULLIF(btrim(object_key), '') IS NOT NULL)
    );

CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_ready
    ON public.vibe_share_attachments (topic_id, created_at DESC, id)
    WHERE deleted_at IS NULL AND upload_status = 'ready' AND storage_object_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.vibe_share_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id UUID NULL REFERENCES public.spaces(id),
    session_no INTEGER NOT NULL,
    share_date DATE NOT NULL,
    archive_status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (space_id, session_no),
    UNIQUE (space_id, share_date),
    CONSTRAINT ck_vibe_share_session_archive CHECK (archive_status IN ('active', 'pending_archive', 'archived'))
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_sessions_space_date
    ON public.vibe_share_sessions (space_id, share_date DESC);

CREATE TABLE IF NOT EXISTS public.vibe_share_session_items (
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    topic_id UUID NOT NULL REFERENCES public.vibe_share_topics(id) ON DELETE CASCADE,
    sort_order INTEGER NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, sort_order),
    UNIQUE (topic_id)
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_session_items_topic
    ON public.vibe_share_session_items (topic_id);

CREATE TABLE IF NOT EXISTS public.vibe_share_session_docs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    doc_type VARCHAR(32) NOT NULL DEFAULT 'meeting_video',
    doc_name TEXT NOT NULL DEFAULT '本期会议视频',
    doc_url TEXT NOT NULL,
    created_by UUID NOT NULL,
    updated_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, doc_type),
    CONSTRAINT ck_vibe_share_doc_type CHECK (doc_type IN ('meeting_video'))
);

CREATE TABLE IF NOT EXISTS public.vibe_share_copywriting (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id UUID NOT NULL REFERENCES public.vibe_share_sessions(id) ON DELETE CASCADE,
    copy_type VARCHAR(32) NOT NULL,
    generated_text TEXT NOT NULL DEFAULT '',
    edited_text TEXT NULL,
    updated_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (session_id, copy_type),
    CONSTRAINT ck_vibe_share_copy_type CHECK (copy_type IN ('pre_notice', 'post_todo'))
);

CREATE INDEX IF NOT EXISTS idx_vibe_share_copywriting_session
    ON public.vibe_share_copywriting (session_id, copy_type);

-- Incremental cleanup folded into the release script.
DROP INDEX IF EXISTS public.idx_vibe_share_topic_users_display_name_trgm;

ALTER TABLE public.vibe_share_topics ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ NULL;

COMMENT ON COLUMN public.vibe_share_topics.deleted_at IS 'Soft deletion timestamp; deleted topics are excluded from public queries.';

CREATE INDEX IF NOT EXISTS idx_vibe_share_topics_active_space_date
    ON public.vibe_share_topics (space_id, share_date DESC, updated_at DESC, id)
    WHERE deleted_at IS NULL;

-- Existing rows remain NULL; submit flow should populate submitted_at on first formal submission.
COMMENT ON COLUMN public.vibe_share_topics.submitted_at IS 'Timestamp of first formal submission.';

-- Source baseline: apps/backend/sql/migrations/add_vibe_share_import.sql
ALTER TABLE public.vibe_share_topics
    ADD COLUMN IF NOT EXISTS legacy_source VARCHAR(64),
    ADD COLUMN IF NOT EXISTS legacy_source_id VARCHAR(255),
    ADD COLUMN IF NOT EXISTS legacy_payload JSONB;

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_topics_legacy_source
    ON public.vibe_share_topics (space_id, legacy_source, legacy_source_id)
    WHERE legacy_source IS NOT NULL AND legacy_source_id IS NOT NULL AND deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/drop_vibe_share_session_status.sql
ALTER TABLE public.vibe_share_sessions
    DROP COLUMN IF EXISTS status;

-- Source baseline: apps/backend/sql/migrations/migrate_vibe_share_attachments_pre_upload.sql
ALTER TABLE public.vibe_share_attachments
    ALTER COLUMN topic_id DROP NOT NULL;

ALTER TABLE public.vibe_share_attachments
    ADD COLUMN IF NOT EXISTS space_id UUID NULL,
    ADD COLUMN IF NOT EXISTS draft_key VARCHAR(128) NULL;

ALTER TABLE public.vibe_share_attachments
    ALTER COLUMN space_id DROP NOT NULL;

ALTER TABLE public.vibe_share_attachments
    DROP CONSTRAINT IF EXISTS ck_vibe_share_attachment_pre_upload_scope;

ALTER TABLE public.vibe_share_attachments
    ADD CONSTRAINT ck_vibe_share_attachment_pre_upload_scope CHECK (
        topic_id IS NOT NULL
        OR NULLIF(BTRIM(draft_key), '') IS NOT NULL
    );

CREATE INDEX IF NOT EXISTS idx_vibe_share_attachments_pre_upload
    ON public.vibe_share_attachments (space_id, draft_key, created_by, created_at DESC)
    WHERE topic_id IS NULL AND deleted_at IS NULL;

-- Source baseline: apps/backend/sql/migrations/migrate_vibe_share_global_space.sql
-- A wildcard VibeShare record is stored without a space association.
ALTER TABLE public.vibe_share_topics
    ALTER COLUMN space_id DROP NOT NULL;

ALTER TABLE public.vibe_share_sessions
    ALTER COLUMN space_id DROP NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_sessions_global_no
    ON public.vibe_share_sessions (session_no)
    WHERE space_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_vibe_share_sessions_global_date
    ON public.vibe_share_sessions (share_date)
    WHERE space_id IS NULL;


-- ===========================================================================
-- 12. Case Management (29 tables)
-- ===========================================================================


-- Source baseline: apps/backend/sql/releases/case-management/case-management-release.sql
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
--     permission_items / permission_group_items / audit_rules 的少量行。
--   · 第 3 段（续）把 case_sets.markdown_format 的检查约束先删后加、放进 plain：首次执行时表是空的；
--     已经执行过旧版本文件的库整份重跑即可，只有这一处会变。
--   · 迁移只前滚、不带回滚段（技术方案 §17 步 2）。上线前请按惯例做库快照。
-- ============================================================================================

-- ============================================================================================
-- 第 1 段 · 前置检查（只读；缺前置表直接报错退出）
-- ============================================================================================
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
    on case_reviews (set_id) where status = 'OPEN';

-- 每集合至多一个 OPEN 评审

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
