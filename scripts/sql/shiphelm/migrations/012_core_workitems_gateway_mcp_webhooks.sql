-- ShipHelm v0.1 core baseline (012): requirements extensions & dual-write business
-- tables, work items, task artifacts/storage/attachments, local gateway & local
-- conversations, MCP credentials/configs, and webhook delivery tables.
-- Idempotent and single-transaction compatible with scripts/sql/shiphelm/migrate.py.

-- ---------------------------------------------------------------------------
-- 1. Requirements, templates, phases, and nodes incremental columns/constraints
-- ---------------------------------------------------------------------------
ALTER TABLE public.requirements
    ALTER COLUMN project_id DROP NOT NULL;

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS current_visible_node_id      uuid         REFERENCES public.requirement_nodes (id),
    ADD COLUMN IF NOT EXISTS released_date                date,
    ADD COLUMN IF NOT EXISTS released_at                  timestamptz,
    ADD COLUMN IF NOT EXISTS fe_expected_release_date     date,
    ADD COLUMN IF NOT EXISTS app_expected_release_date    date,
    ADD COLUMN IF NOT EXISTS server_expected_release_date date,
    ADD COLUMN IF NOT EXISTS business_id                  uuid         REFERENCES public.business (id),
    ADD COLUMN IF NOT EXISTS lead_business_id             uuid         REFERENCES public.business (id),
    ADD COLUMN IF NOT EXISTS is_urgent                    boolean      NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS requires_translation         boolean      NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS requirement_type             varchar(32)  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS source_type                  varchar(32)  NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS proposed_at                  timestamptz,
    ADD COLUMN IF NOT EXISTS parent_requirement_id        uuid         REFERENCES public.requirements (id),
    ADD COLUMN IF NOT EXISTS terminate_reason             text,
    ADD COLUMN IF NOT EXISTS iteration_id                 uuid,
    ADD COLUMN IF NOT EXISTS summary                      varchar(300) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS info_review_client_types     text[],
    ADD COLUMN IF NOT EXISTS info_review_complexity       varchar(8),
    ADD COLUMN IF NOT EXISTS info_review_requirement_type varchar(32),
    ADD COLUMN IF NOT EXISTS info_review_sites            text[];

ALTER TABLE public.requirements
    ALTER COLUMN priority SET DEFAULT 'P2';

ALTER TABLE public.requirements
    DROP CONSTRAINT IF EXISTS requirements_status_check;

ALTER TABLE public.requirements
    ADD CONSTRAINT requirements_status_check
    CHECK (status IN ('PENDING', 'ACTIVE', 'DONE', 'TERMINATED', 'SUSPENDED'));

ALTER TABLE public.requirements
    DROP CONSTRAINT IF EXISTS requirements_current_phase_code_check;

ALTER TABLE public.requirements
    ADD CONSTRAINT requirements_current_phase_code_check
    CHECK (current_phase_code IN (
        'START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'ACCEPTANCE', 'RELEASE',
        'REVIEW', 'SCHEDULING', 'TEST', 'PRE_RELEASE', 'ASSESSMENT', 'LOCAL_REVIEW'
    ));

ALTER TABLE public.requirement_phases
    DROP CONSTRAINT IF EXISTS requirement_phases_phase_code_check;

ALTER TABLE public.requirement_phases
    ADD CONSTRAINT requirement_phases_phase_code_check
    CHECK (phase_code IN (
        'START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'ACCEPTANCE', 'RELEASE',
        'REVIEW', 'SCHEDULING', 'TEST', 'PRE_RELEASE', 'ASSESSMENT', 'LOCAL_REVIEW'
    ));

ALTER TABLE public.requirement_phases
    DROP CONSTRAINT IF EXISTS requirement_phases_phase_order_check;

ALTER TABLE public.requirement_phases
    ADD CONSTRAINT requirement_phases_phase_order_check
    CHECK (phase_order >= 1);

ALTER TABLE public.requirement_templates
    ADD COLUMN IF NOT EXISTS selectable boolean NOT NULL DEFAULT true;

ALTER TABLE public.requirement_template_phases
    DROP CONSTRAINT IF EXISTS requirement_template_phases_phase_code_check;

ALTER TABLE public.requirement_template_phases
    ADD CONSTRAINT requirement_template_phases_phase_code_check
    CHECK (phase_code IN (
        'START', 'RESEARCH', 'DESIGN', 'IMPLEMENT', 'ACCEPTANCE', 'RELEASE',
        'REVIEW', 'SCHEDULING', 'TEST', 'PRE_RELEASE', 'ASSESSMENT', 'LOCAL_REVIEW'
    ));

ALTER TABLE public.requirement_template_phases
    DROP CONSTRAINT IF EXISTS requirement_template_phases_phase_order_check;

ALTER TABLE public.requirement_template_phases
    ADD CONSTRAINT requirement_template_phases_phase_order_check
    CHECK (phase_order >= 1);

ALTER TABLE public.requirement_template_nodes
    ADD COLUMN IF NOT EXISTS category             varchar(64),
    ADD COLUMN IF NOT EXISTS default_task_rules   jsonb,
    ADD COLUMN IF NOT EXISTS skip_task_generation boolean      NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS status_text          varchar(255);

ALTER TABLE public.requirement_nodes
    ADD COLUMN IF NOT EXISTS skip_task_generation boolean     NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS planned_start_at     timestamptz,
    ADD COLUMN IF NOT EXISTS planned_end_at       timestamptz,
    ADD COLUMN IF NOT EXISTS estimate_days        varchar(32),
    ADD COLUMN IF NOT EXISTS rollback_mark_type   varchar(32),
    ADD COLUMN IF NOT EXISTS default_task_rules   jsonb;

CREATE INDEX IF NOT EXISTS idx_requirements_business_id
    ON public.requirements (business_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_lead_business_id
    ON public.requirements (lead_business_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirements_iteration_id
    ON public.requirements (iteration_id)
    WHERE deleted_at IS NULL AND iteration_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 2. Requirement dual-write business tables, comments, relations, and tags
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.requirement_business (
    requirement_id uuid        NOT NULL REFERENCES public.requirements (id),
    business_id    uuid        NOT NULL REFERENCES public.business (id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (requirement_id, business_id)
);

CREATE INDEX IF NOT EXISTS idx_requirement_business_bid
    ON public.requirement_business (business_id);

CREATE TABLE IF NOT EXISTS public.requirement_business_line (
    requirement_id uuid        NOT NULL REFERENCES public.requirements (id),
    business_id    uuid        NOT NULL REFERENCES public.business (id),
    business_type  varchar(32) NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    PRIMARY KEY (requirement_id, business_id, business_type),
    CONSTRAINT chk_requirement_business_line_type
        CHECK (business_type IN ('INITIATOR', 'LEAD', 'COLLABORATION'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_business_line_initiator
    ON public.requirement_business_line (requirement_id)
    WHERE business_type = 'INITIATOR' AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_business_line_lead
    ON public.requirement_business_line (requirement_id)
    WHERE business_type = 'LEAD' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_business_line_bid_type
    ON public.requirement_business_line (business_id, business_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.requirement_comments (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type        varchar(32) NOT NULL DEFAULT 'requirement'
                       CONSTRAINT chk_entity_type CHECK (entity_type IN ('requirement', 'card', 'project', 'issue', 'bug')),
    entity_id          uuid        NOT NULL,
    parent_id          uuid,
    content            text        NOT NULL,
    mentioned_user_ids uuid[]      NOT NULL DEFAULT '{}',
    created_by         uuid        NOT NULL,
    updated_by         uuid,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz
);

CREATE INDEX IF NOT EXISTS idx_comments_entity
    ON public.requirement_comments (entity_type, entity_id, created_at)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_comments_parent
    ON public.requirement_comments (parent_id, created_at)
    WHERE deleted_at IS NULL AND parent_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_comments_mentioned
    ON public.requirement_comments USING gin (mentioned_user_ids);

CREATE INDEX IF NOT EXISTS idx_comments_created_by
    ON public.requirement_comments (created_by, created_at)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.requirement_relations (
    id             uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id uuid         NOT NULL REFERENCES public.requirements (id),
    target_id      uuid         NOT NULL REFERENCES public.requirements (id),
    relation_type  text[]       NOT NULL DEFAULT '{}',
    created_by     varchar(255) DEFAULT '',
    created_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    CONSTRAINT uq_requirement_relations_pair UNIQUE (requirement_id, target_id)
);

CREATE INDEX IF NOT EXISTS idx_req_relations_req
    ON public.requirement_relations (requirement_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_req_relations_tgt
    ON public.requirement_relations (target_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.requirement_tags (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    requirement_id uuid        NOT NULL REFERENCES public.requirements (id),
    tag_id         uuid        NOT NULL REFERENCES public.tags (id),
    created_by     uuid        NULL REFERENCES public.users (id),
    created_at     timestamptz NOT NULL DEFAULT now(),
    deleted_at     timestamptz NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_requirement_tags_active
    ON public.requirement_tags (requirement_id, tag_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_tags_tag
    ON public.requirement_tags (tag_id)
    WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 3. Work items, requirement_tasks extensions, storage, artifacts, attachments
-- ---------------------------------------------------------------------------
CREATE SEQUENCE IF NOT EXISTS public.work_item_no_seq;
CREATE SEQUENCE IF NOT EXISTS public.artifact_no_seq;

CREATE TABLE IF NOT EXISTS public.work_items (
    id                   uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    work_item_no         varchar      DEFAULT ('WI-' || nextval('public.work_item_no_seq')),
    requirement_id       uuid         REFERENCES public.requirements (id),
    requirement_node_id  uuid         REFERENCES public.requirement_nodes (id),
    source_work_item_id  uuid         REFERENCES public.work_items (id),
    work_item_type       varchar(32)  NOT NULL DEFAULT 'task',
    title                varchar(256) NOT NULL,
    description          text         NOT NULL DEFAULT '',
    assignee_user_id     uuid         REFERENCES public.users (id),
    status               varchar(32)  NOT NULL DEFAULT 'pending',
    release_tag          varchar(64),
    planned_start_at     timestamptz,
    planned_end_at       timestamptz,
    estimate_days        varchar(32),
    started_at           timestamptz,
    completed_at         timestamptz,
    extra                jsonb        NOT NULL DEFAULT '{}'::jsonb,
    created_at           timestamptz  NOT NULL DEFAULT now(),
    updated_at           timestamptz  NOT NULL DEFAULT now(),
    created_by           uuid         REFERENCES public.users (id),
    updated_by           uuid         REFERENCES public.users (id),
    deleted_at           timestamptz,
    task_kind            varchar(16)  CONSTRAINT work_items_task_kind_check CHECK (task_kind IS NULL OR task_kind IN ('delivery', 'operation')),
    task_sub_type        varchar(16)  CONSTRAINT work_items_task_sub_type_check CHECK (task_sub_type IS NULL OR task_sub_type IN ('default', 'review', 'release')),
    review_result        varchar(16)  CONSTRAINT work_items_review_result_check CHECK (
        review_result IS NULL OR (
            task_sub_type IS NOT DISTINCT FROM 'review'
            AND review_result IN ('passed', 'failed')
        )
    ),
    source_task_rule_key varchar(64)
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_work_items_work_item_no
    ON public.work_items (work_item_no)
    WHERE work_item_no IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_work_items_requirement_id
    ON public.work_items (requirement_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_work_items_node_id
    ON public.work_items (requirement_node_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_work_items_assignee_id
    ON public.work_items (assignee_user_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_work_items_source_work_item_id
    ON public.work_items (source_work_item_id)
    WHERE source_work_item_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_work_items_requirement_info_review
    ON public.work_items (requirement_id)
    WHERE work_item_type = 'review'
      AND deleted_at IS NULL
      AND source_work_item_id IS NULL
      AND extra #>> '{review,reviewType}' = 'REQUIREMENT_INFO_REVIEW';

CREATE UNIQUE INDEX IF NOT EXISTS uk_work_items_quality_review_source
    ON public.work_items (source_work_item_id)
    WHERE work_item_type = 'review'
      AND deleted_at IS NULL
      AND source_work_item_id IS NOT NULL;

ALTER TABLE public.requirement_tasks
    ALTER COLUMN requirement_id DROP NOT NULL,
    ALTER COLUMN requirement_node_id DROP NOT NULL;

ALTER TABLE public.requirement_tasks
    ADD COLUMN IF NOT EXISTS assignee_user_id uuid REFERENCES public.users (id),
    ADD COLUMN IF NOT EXISTS work_item_id     uuid REFERENCES public.work_items (id);

CREATE INDEX IF NOT EXISTS idx_requirement_tasks_work_item_id
    ON public.requirement_tasks (work_item_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_requirement_tasks_assignee_user_id
    ON public.requirement_tasks (assignee_user_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.storage_objects (
    id           uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    provider     varchar(32)  NOT NULL,
    bucket       text         NOT NULL,
    object_key   text         NOT NULL,
    region       text,
    content_type varchar(128),
    size_bytes   bigint,
    checksum     varchar(128),
    status       varchar(32)  NOT NULL DEFAULT 'ACTIVE'
                 CONSTRAINT storage_objects_status_check CHECK (
                     status IN ('PENDING', 'ACTIVE', 'ORPHAN', 'CORRUPTED', 'DELETED', 'deleted', 'DRAFT', 'draft')
                 ),
    created_at   timestamptz  NOT NULL DEFAULT now(),
    updated_at   timestamptz  NOT NULL DEFAULT now(),
    created_by   uuid         REFERENCES public.users (id),
    updated_by   uuid         REFERENCES public.users (id),
    deleted_at   timestamptz,
    extra        jsonb        NOT NULL DEFAULT '{}'::jsonb,
    UNIQUE (bucket, object_key)
);

CREATE INDEX IF NOT EXISTS idx_storage_objects_status
    ON public.storage_objects (status);

CREATE INDEX IF NOT EXISTS idx_storage_objects_deleted
    ON public.storage_objects (deleted_at);

CREATE INDEX IF NOT EXISTS idx_storage_objects_draft_created
    ON public.storage_objects (created_at)
    WHERE lower(status) = 'draft' AND deleted_at IS NULL;

-- Skills incremental columns depending on spaces and storage_objects.
ALTER TABLE public.skills
    ADD COLUMN IF NOT EXISTS space_id                      uuid         REFERENCES public.spaces (id),
    ADD COLUMN IF NOT EXISTS applicable_audience_scenarios text,
    ADD COLUMN IF NOT EXISTS usage_flow                    text,
    ADD COLUMN IF NOT EXISTS current_storage_object_id     uuid         REFERENCES public.storage_objects (id),
    ADD COLUMN IF NOT EXISTS package_storage_object_id     uuid         REFERENCES public.storage_objects (id),
    ADD COLUMN IF NOT EXISTS content_checksum              varchar(128);

CREATE TABLE IF NOT EXISTS public.task_artifacts (
    id                  uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    artifact_no         varchar      DEFAULT ('ART-' || nextval('public.artifact_no_seq')),
    requirement_id      uuid         REFERENCES public.requirements (id),
    task_id             uuid         REFERENCES public.requirement_tasks (id),
    requirement_node_id uuid         REFERENCES public.requirement_nodes (id),
    work_item_id        uuid         REFERENCES public.work_items (id),
    storage_object_id   uuid         REFERENCES public.storage_objects (id),
    format              varchar(32)  NOT NULL,
    mime_type           varchar(128) NOT NULL,
    file_name           varchar(512),
    title               varchar(512),
    size_bytes          bigint,
    checksum_sha256     varchar(128),
    status              varchar(32)  NOT NULL DEFAULT 'ACTIVE',
    artifact_type       varchar(32)  NOT NULL DEFAULT 'DRAFT'
                        CONSTRAINT task_artifacts_artifact_type_check CHECK (artifact_type IN ('WORK_ITEM_INPUT', 'DRAFT', 'FINAL')),
    artifact_kind       varchar(16)  NOT NULL DEFAULT 'FILE'
                        CONSTRAINT task_artifacts_artifact_kind_check CHECK (artifact_kind IN ('FILE', 'LINK')),
    source_url          text,
    created_at          timestamptz  NOT NULL DEFAULT now(),
    updated_at          timestamptz  NOT NULL DEFAULT now(),
    created_by          uuid         REFERENCES public.users (id),
    updated_by          uuid         REFERENCES public.users (id),
    deleted_at          timestamptz,
    extra               jsonb        NOT NULL DEFAULT '{}'::jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_task_artifacts_artifact_no
    ON public.task_artifacts (artifact_no)
    WHERE artifact_no IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_task_artifacts_task
    ON public.task_artifacts (task_id);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_node
    ON public.task_artifacts (requirement_node_id);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_work_item
    ON public.task_artifacts (work_item_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_task_artifacts_storage
    ON public.task_artifacts (storage_object_id);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_status
    ON public.task_artifacts (status);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_deleted
    ON public.task_artifacts (deleted_at);

CREATE INDEX IF NOT EXISTS idx_task_artifacts_requirement_documents
    ON public.task_artifacts (requirement_id, created_at)
    WHERE requirement_node_id IS NULL AND work_item_id IS NULL AND deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.task_owner_bindings (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    task_id    uuid        NOT NULL REFERENCES public.requirement_tasks (id),
    owner_type varchar(32) NOT NULL,
    owner_id   uuid        NOT NULL,
    created_by uuid        REFERENCES public.users (id),
    updated_by uuid        REFERENCES public.users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT chk_task_owner_bindings_type CHECK (owner_type IN ('requirement', 'mission'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_task_owner_bindings_task_active
    ON public.task_owner_bindings (task_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_task_owner_bindings_owner_active
    ON public.task_owner_bindings (owner_type, owner_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.artifacts_owner_bindings (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    artifact_id uuid        NOT NULL REFERENCES public.task_artifacts (id),
    owner_type  varchar(32) NOT NULL,
    owner_id    uuid        NOT NULL,
    created_by  uuid        REFERENCES public.users (id),
    updated_by  uuid        REFERENCES public.users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,
    CONSTRAINT chk_artifacts_owner_bindings_type CHECK (owner_type IN ('mission'))
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_artifacts_owner_bindings_artifact_active
    ON public.artifacts_owner_bindings (artifact_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_artifacts_owner_bindings_owner_active
    ON public.artifacts_owner_bindings (owner_type, owner_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.attachments (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    entity_type varchar(32) NOT NULL,
    entity_id   uuid        NOT NULL,
    file_url    text        NOT NULL,
    file_name   text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_attachments_entity_created
    ON public.attachments (entity_type, entity_id, created_at DESC);

CREATE TABLE IF NOT EXISTS public.activity_attachments (
    id                uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    item_type         varchar(32)  NOT NULL,
    item_id           uuid         NOT NULL,
    storage_object_id uuid         NULL REFERENCES public.storage_objects (id),
    file_name         varchar(255) NOT NULL,
    file_url          text         NOT NULL,
    file_size         bigint       NOT NULL DEFAULT 0,
    content_type      varchar(128) NOT NULL DEFAULT 'application/octet-stream',
    created_at        timestamptz  NOT NULL DEFAULT now(),
    created_by        uuid         NOT NULL,
    deleted_at        timestamptz  NULL
);

CREATE INDEX IF NOT EXISTS idx_activity_attachments_item
    ON public.activity_attachments (item_type, item_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_activity_attachments_storage
    ON public.activity_attachments (storage_object_id)
    WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 4. Local Gateway & Local Conversation tables (6 tables + gateway_configs)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.gateway_configs (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     uuid        NOT NULL UNIQUE REFERENCES public.users (id),
    gateway_url text        NOT NULL,
    enabled     boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS public.local_gateway_devices (
    id                    uuid         PRIMARY KEY,
    user_id               uuid         NOT NULL REFERENCES public.users (id),
    device_name           varchar(128) NOT NULL DEFAULT 'My Device',
    platform              varchar(16)  NOT NULL CHECK (platform IN ('darwin', 'linux', 'windows')),
    arch                  varchar(16)  NOT NULL CHECK (arch IN ('arm64', 'amd64')),
    device_token_hash     bytea        NOT NULL,
    gateway_version       varchar(64),
    protocol_version      integer,
    capabilities          jsonb        NOT NULL DEFAULT '[]'::jsonb,
    provider_capabilities jsonb        NOT NULL DEFAULT '[]'::jsonb,
    last_boot_id          uuid,
    last_connection_id    uuid,
    last_seen_at          timestamptz,
    bound_at              timestamptz  NOT NULL DEFAULT now(),
    revoked_at            timestamptz,
    created_at            timestamptz  NOT NULL DEFAULT now(),
    updated_at            timestamptz  NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_gateway_devices_active_user
    ON public.local_gateway_devices (user_id)
    WHERE revoked_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_gateway_devices_token_hash
    ON public.local_gateway_devices (device_token_hash);

CREATE TABLE IF NOT EXISTS public.local_conversations (
    id                          uuid         PRIMARY KEY,
    user_id                     uuid         NOT NULL REFERENCES public.users (id),
    requirement_id              uuid,
    work_item_id                uuid,
    gateway_id                  uuid         REFERENCES public.local_gateway_devices (id),
    workflow_step_id            uuid,
    title                       varchar(255) NOT NULL,
    provider                    varchar(16)  CHECK (provider IN ('codex', 'cursor', 'claude')),
    provider_locked_at          timestamptz,
    current_provider_session_id text,
    workspace_ref               varchar(128),
    last_model                  varchar(255),
    status                      varchar(16)  NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    queue_paused                boolean      NOT NULL DEFAULT false,
    state_version               bigint       NOT NULL DEFAULT 1,
    archived_at                 timestamptz,
    created_at                  timestamptz  NOT NULL DEFAULT now(),
    updated_at                  timestamptz  NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_local_conversations_user_status_updated
    ON public.local_conversations (user_id, status, updated_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_local_conversations_user_requirement_updated
    ON public.local_conversations (user_id, requirement_id, updated_at DESC)
    WHERE requirement_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_local_conversations_user_work_item_updated
    ON public.local_conversations (user_id, work_item_id, updated_at DESC)
    WHERE work_item_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS ix_conversation_workflow_user_status
    ON public.local_conversations (workflow_step_id, user_id, status, updated_at DESC, id DESC)
    WHERE workflow_step_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.local_conversation_messages (
    id                  uuid        PRIMARY KEY,
    conversation_id     uuid        NOT NULL REFERENCES public.local_conversations (id),
    run_id              uuid,
    reply_to_message_id uuid        REFERENCES public.local_conversation_messages (id),
    role                varchar(16) NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content             text        NOT NULL,
    content_meta        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    client_request_id   uuid,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_messages_client_request
    ON public.local_conversation_messages (conversation_id, client_request_id)
    WHERE client_request_id IS NOT NULL AND role = 'user';

CREATE INDEX IF NOT EXISTS idx_local_messages_conversation_created
    ON public.local_conversation_messages (conversation_id, created_at ASC, id ASC);

CREATE TABLE IF NOT EXISTS public.local_conversation_runs (
    id                         uuid         PRIMARY KEY,
    conversation_id            uuid         NOT NULL REFERENCES public.local_conversations (id),
    user_id                    uuid         NOT NULL REFERENCES public.users (id),
    user_message_id            uuid         NOT NULL REFERENCES public.local_conversation_messages (id),
    assistant_message_id       uuid         REFERENCES public.local_conversation_messages (id),
    gateway_id                 uuid         REFERENCES public.local_gateway_devices (id),
    provider                   varchar(16)  NOT NULL CHECK (provider IN ('codex', 'cursor', 'claude')),
    model                      varchar(255),
    provider_session_id_before text,
    provider_session_id_after  text,
    workspace_ref              varchar(128),
    agent_snapshot             jsonb        NOT NULL DEFAULT '{}'::jsonb,
    skill_refs                 jsonb        NOT NULL DEFAULT '[]'::jsonb,
    local_skill_refs           jsonb        NOT NULL DEFAULT '[]'::jsonb,
    file_refs                  jsonb        NOT NULL DEFAULT '[]'::jsonb,
    prompt_snapshot            text         NOT NULL,
    status                     varchar(32)  NOT NULL,
    status_reason_code         varchar(128),
    status_reason_message      text,
    dispatch_version           integer      NOT NULL DEFAULT 1,
    dispatch_request_id        uuid,
    dispatch_retry_count       integer      NOT NULL DEFAULT 0,
    next_dispatch_at           timestamptz,
    accepted_boot_id           uuid,
    state_version              bigint       NOT NULL DEFAULT 1,
    persisted_through_seq      bigint       NOT NULL DEFAULT 0,
    final_text                 text,
    usage                      jsonb        NOT NULL DEFAULT '{}'::jsonb,
    exit_code                  integer,
    workflow_input_revision    bigint,
    workflow_request_sequence  bigint,
    workflow_projection_status varchar(16),
    workflow_projection_error  text,
    workflow_projection_retry_at timestamptz,
    workflow_tool_state        jsonb,
    workflow_projection_issues jsonb,
    workflow_saved_output_ids  jsonb        NOT NULL DEFAULT '[]'::jsonb,
    workflow_repair_state      varchar(24)  NOT NULL DEFAULT 'NONE'
                               CHECK (workflow_repair_state IN ('NONE', 'PENDING', 'QUEUED', 'SKIPPED', 'FAILED')),
    workflow_repair_run_id     uuid         REFERENCES public.local_conversation_runs (id) ON DELETE SET NULL,
    workflow_repair_message    text         NOT NULL DEFAULT '',
    created_at                 timestamptz  NOT NULL DEFAULT now(),
    dispatched_at              timestamptz,
    accepted_at                timestamptz,
    started_at                 timestamptz,
    stopping_at                timestamptz,
    unconfirmed_at             timestamptz,
    finished_at                timestamptz,
    updated_at                 timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ck_local_run_status CHECK (status IN (
        'queued', 'dispatched', 'running', 'running_unconfirmed', 'stopping',
        'completed', 'failed', 'stopped', 'cancelled', 'interrupted'
    )),
    CONSTRAINT ck_local_run_workflow_context CHECK (
        (workflow_input_revision IS NULL AND workflow_request_sequence IS NULL AND workflow_projection_status IS NULL)
        OR (
            workflow_input_revision IS NOT NULL AND workflow_input_revision >= 1
            AND workflow_request_sequence IS NOT NULL AND workflow_request_sequence >= 1
            AND workflow_projection_status IS NOT NULL
            AND workflow_projection_status IN ('PENDING', 'SUCCEEDED', 'NO_OUTPUT', 'FAILED', 'STALE')
        )
    ),
    CONSTRAINT uq_local_run_user_message UNIQUE (user_message_id)
);

DO $fk$
<<add_fk>>
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'fk_local_message_run'
          AND connamespace = current_schema()::regnamespace
    ) THEN
        ALTER TABLE public.local_conversation_messages
            ADD CONSTRAINT fk_local_message_run
            FOREIGN KEY (run_id) REFERENCES public.local_conversation_runs (id);
    END IF;
END add_fk;
$fk$;

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_messages_run_assistant
    ON public.local_conversation_messages (run_id)
    WHERE run_id IS NOT NULL AND role = 'assistant';

CREATE UNIQUE INDEX IF NOT EXISTS uq_local_runs_one_active_per_conversation
    ON public.local_conversation_runs (conversation_id)
    WHERE status IN ('dispatched', 'running', 'running_unconfirmed', 'stopping');

CREATE INDEX IF NOT EXISTS idx_local_runs_conversation_created
    ON public.local_conversation_runs (conversation_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_local_runs_gateway_dispatch
    ON public.local_conversation_runs (gateway_id, status, created_at ASC)
    WHERE status IN ('queued', 'dispatched');

CREATE INDEX IF NOT EXISTS idx_local_runs_gateway_active
    ON public.local_conversation_runs (gateway_id, status)
    WHERE status IN ('running', 'running_unconfirmed', 'stopping');

CREATE INDEX IF NOT EXISTS idx_local_runs_dispatch_retry
    ON public.local_conversation_runs (gateway_id, next_dispatch_at)
    WHERE status = 'dispatched' AND accepted_at IS NULL;

CREATE INDEX IF NOT EXISTS ix_workflow_run_projection
    ON public.local_conversation_runs (workflow_projection_retry_at, id)
    WHERE status = 'completed' AND workflow_projection_status = 'PENDING';

CREATE UNIQUE INDEX IF NOT EXISTS ux_local_runs_workflow_repair_run
    ON public.local_conversation_runs (workflow_repair_run_id)
    WHERE workflow_repair_run_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS ix_local_runs_workflow_repair_pending
    ON public.local_conversation_runs (created_at, id)
    WHERE workflow_repair_state = 'PENDING';

CREATE OR REPLACE FUNCTION public.pause_local_conversation_queue()
RETURNS trigger
LANGUAGE plpgsql
AS $fn$
<<pause_queue>>
BEGIN
    IF NEW.status IN ('failed', 'stopped', 'interrupted') AND OLD.status IS DISTINCT FROM NEW.status THEN
        UPDATE public.local_conversations
        SET queue_paused = true, state_version = state_version + 1, updated_at = now()
        WHERE id = NEW.conversation_id;
    END IF;
    RETURN NEW;
END pause_queue;
$fn$;

DROP TRIGGER IF EXISTS local_run_pause_queue ON public.local_conversation_runs;
CREATE TRIGGER local_run_pause_queue
    AFTER UPDATE OF status ON public.local_conversation_runs
    FOR EACH ROW
    EXECUTE FUNCTION public.pause_local_conversation_queue();

CREATE TABLE IF NOT EXISTS public.local_conversation_run_events (
    run_id            uuid        NOT NULL REFERENCES public.local_conversation_runs (id),
    seq               bigint      NOT NULL CHECK (seq > 0),
    conversation_id   uuid        NOT NULL REFERENCES public.local_conversations (id),
    event_type        varchar(32) NOT NULL,
    event_name        varchar(64) NOT NULL,
    execution_boot_id uuid        NOT NULL,
    data              jsonb       NOT NULL DEFAULT '{}'::jsonb,
    raw_payload       jsonb,
    payload_sha256    bytea       NOT NULL,
    emitted_at        timestamptz NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz NOT NULL DEFAULT (now() + INTERVAL '90 days'),
    PRIMARY KEY (run_id, seq),
    CONSTRAINT ck_local_run_event_type CHECK (event_type IN (
        'lifecycle', 'provider_session', 'text', 'thinking', 'tool_use',
        'tool_result', 'usage', 'error', 'diagnostic', 'result'
    ))
);

CREATE INDEX IF NOT EXISTS idx_local_run_events_conversation_created
    ON public.local_conversation_run_events (conversation_id, created_at ASC);

CREATE INDEX IF NOT EXISTS idx_local_run_events_expiry
    ON public.local_conversation_run_events (expires_at);

CREATE TABLE IF NOT EXISTS public.local_conversation_artifacts (
    id                        uuid        PRIMARY KEY,
    user_id                   uuid        NOT NULL REFERENCES public.users (id),
    work_item_id              uuid        NOT NULL,
    requirement_id            uuid        NOT NULL,
    gateway_id                uuid        NOT NULL REFERENCES public.local_gateway_devices (id),
    file_path                 text        NOT NULL CHECK (left(file_path, 1) = '/'),
    path_hash                 char(64)    NOT NULL,
    sources                   jsonb       NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(sources) = 'object'),
    status                    varchar(16) NOT NULL DEFAULT 'unpublished' CHECK (status IN ('unpublished', 'published')),
    last_published_artifact_id uuid,
    published_at              timestamptz,
    created_at                timestamptz NOT NULL DEFAULT now(),
    updated_at                timestamptz NOT NULL DEFAULT now(),
    deleted_at                timestamptz,
    UNIQUE (user_id, work_item_id, gateway_id, path_hash),
    CHECK (
        (status = 'unpublished' AND published_at IS NULL AND last_published_artifact_id IS NULL)
        OR (status = 'published' AND published_at IS NOT NULL AND last_published_artifact_id IS NOT NULL)
    )
);

CREATE INDEX IF NOT EXISTS idx_local_artifacts_task_status
    ON public.local_conversation_artifacts (user_id, work_item_id, status, updated_at DESC, id);

CREATE INDEX IF NOT EXISTS idx_local_artifacts_sources
    ON public.local_conversation_artifacts USING gin (sources);

-- ---------------------------------------------------------------------------
-- 5. MCP credentials & server configurations
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.agent_api_credentials (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id         uuid        NOT NULL REFERENCES public.users (id),
    name            text        NOT NULL,
    secret_hash     text        NOT NULL,
    secret_prefix   text        NOT NULL,
    scopes          jsonb       NOT NULL DEFAULT '[]'::jsonb,
    allowed_clients jsonb       NOT NULL DEFAULT '[]'::jsonb,
    status          text        NOT NULL DEFAULT 'active',
    credential_type text        NOT NULL DEFAULT 'personal',
    expires_at      timestamptz NULL,
    last_used_at    timestamptz NULL,
    created_by      uuid        NULL REFERENCES public.users (id),
    revoked_at      timestamptz NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz NULL,
    CONSTRAINT agent_api_credentials_status_check CHECK (status IN ('active', 'disabled', 'revoked')),
    CONSTRAINT agent_api_credentials_type_check CHECK (credential_type IN ('system', 'personal'))
);

CREATE INDEX IF NOT EXISTS idx_agent_api_credentials_user_active
    ON public.agent_api_credentials (user_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_agent_api_credentials_active_lookup
    ON public.agent_api_credentials (id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_agent_api_credentials_user_type
    ON public.agent_api_credentials (user_id, credential_type, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uniq_agent_api_credentials_dated_name
    ON public.agent_api_credentials (user_id, lower(btrim(name)))
    WHERE deleted_at IS NULL AND expires_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.mcp_server_configs (
    id         uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    name       varchar(128) NOT NULL,
    scope      varchar(32)  NOT NULL DEFAULT 'GLOBAL',
    skill_id   uuid         REFERENCES public.skills (id),
    command    text         NOT NULL,
    args       jsonb        NOT NULL DEFAULT '[]'::jsonb,
    env        jsonb        NOT NULL DEFAULT '{}'::jsonb,
    enabled    boolean      NOT NULL DEFAULT true,
    sort_order integer      NOT NULL DEFAULT 0,
    created_at timestamptz  NOT NULL DEFAULT now(),
    updated_at timestamptz  NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_mcp_server_configs_scope_enabled
    ON public.mcp_server_configs (scope, enabled, sort_order ASC);

-- ---------------------------------------------------------------------------
-- 6. Webhook subscriptions, events, deliveries, attempts, and fanout cursors
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.webhook_subscriptions (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name                    text        NOT NULL,
    scope_type              text        NOT NULL,
    scope_id                text        NOT NULL DEFAULT '',
    preset                  text        NOT NULL DEFAULT '',
    url                     text        NOT NULL,
    method                  text        NOT NULL DEFAULT 'POST',
    timeout_seconds         integer     NOT NULL DEFAULT 10,
    events                  jsonb       NOT NULL DEFAULT '[]'::jsonb,
    filters                 jsonb       NOT NULL DEFAULT '{}'::jsonb,
    headers                 jsonb       NOT NULL DEFAULT '{}'::jsonb,
    secret_ref              text        NOT NULL DEFAULT '',
    secret_ciphertext       text        NOT NULL DEFAULT '',
    signature_algo          text        NOT NULL DEFAULT 'hmac-sha256',
    signature_header        text        NOT NULL DEFAULT 'X-ShipHelm-Signature',
    payload_mode            text        NOT NULL DEFAULT 'standard',
    payload_template        jsonb       NOT NULL DEFAULT '{}'::jsonb,
    max_concurrency         integer     NOT NULL DEFAULT 0,
    max_requests_per_minute integer     NOT NULL DEFAULT 0,
    enabled                 boolean     NOT NULL DEFAULT true,
    paused_by_system        boolean     NOT NULL DEFAULT false,
    paused_reason           text        NOT NULL DEFAULT '',
    consecutive_failures    integer     NOT NULL DEFAULT 0,
    created_by              text        NOT NULL DEFAULT '',
    updated_by              text        NOT NULL DEFAULT '',
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chk_webhook_subscriptions_payload_mode CHECK (payload_mode IN ('standard', 'transformed'))
);

CREATE INDEX IF NOT EXISTS ix_webhook_subscriptions_user
    ON public.webhook_subscriptions (scope_id)
    WHERE scope_type = 'user';

CREATE TABLE IF NOT EXISTS public.webhook_events (
    id                bigserial   PRIMARY KEY,
    event_id          uuid        NOT NULL UNIQUE,
    event_type        text        NOT NULL,
    aggregate_type    text        NOT NULL,
    aggregate_id      text        NOT NULL,
    object_type       text        NOT NULL DEFAULT '',
    object_id         text        NOT NULL DEFAULT '',
    aggregate_version bigint      NOT NULL DEFAULT 0,
    scope_type        text        NOT NULL DEFAULT '',
    scope_id          text        NOT NULL DEFAULT '',
    payload           jsonb       NOT NULL,
    payload_hash      text        NOT NULL DEFAULT '',
    actor_user_id     text        NOT NULL DEFAULT '',
    status            text        NOT NULL DEFAULT 'pending',
    lane              text        NOT NULL DEFAULT 'default',
    trace_id          text        NOT NULL DEFAULT '',
    correlation_id    text        NOT NULL DEFAULT '',
    causation_id      text        NOT NULL DEFAULT '',
    occurred_at       timestamptz NOT NULL,
    available_at      timestamptz NOT NULL DEFAULT now(),
    created_at        timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chk_webhook_events_status CHECK (status IN ('pending', 'dispatched', 'stale'))
);

CREATE INDEX IF NOT EXISTS idx_webhook_events_dispatch
    ON public.webhook_events (status, lane, available_at, id);

CREATE INDEX IF NOT EXISTS idx_webhook_events_aggregate
    ON public.webhook_events (aggregate_type, aggregate_id, aggregate_version);

CREATE UNIQUE INDEX IF NOT EXISTS idx_webhook_events_natural_key
    ON public.webhook_events (event_type, aggregate_type, aggregate_id, aggregate_version, lane, payload_hash);

CREATE TABLE IF NOT EXISTS public.webhook_deliveries (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id       uuid        NOT NULL REFERENCES public.webhook_subscriptions (id),
    event_id              text        NOT NULL,
    event_type            text        NOT NULL,
    object_type           text        NOT NULL DEFAULT '',
    object_id             text        NOT NULL DEFAULT '',
    status                text        NOT NULL,
    attempt_count         integer     NOT NULL DEFAULT 0,
    next_attempt_at       timestamptz NOT NULL DEFAULT now(),
    request_hash          text        NOT NULL DEFAULT '',
    request_body_excerpt  text        NOT NULL DEFAULT '',
    response_status       integer     NOT NULL DEFAULT 0,
    response_body_hash    text        NOT NULL DEFAULT '',
    response_body_excerpt text        NOT NULL DEFAULT '',
    error_message         text        NOT NULL DEFAULT '',
    trace_id              text        NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    UNIQUE (subscription_id, event_id),
    CONSTRAINT chk_webhook_deliveries_status CHECK (status IN ('pending', 'sending', 'succeeded', 'retry_wait', 'failed_final'))
);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_retry
    ON public.webhook_deliveries (status, next_attempt_at, id);

CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_object
    ON public.webhook_deliveries (object_type, object_id, status);

CREATE TABLE IF NOT EXISTS public.webhook_delivery_attempts (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    delivery_id        uuid        NOT NULL REFERENCES public.webhook_deliveries (id),
    attempt_no         integer     NOT NULL,
    request_hash       text        NOT NULL DEFAULT '',
    response_status    integer     NOT NULL DEFAULT 0,
    response_body_hash text        NOT NULL DEFAULT '',
    error_message      text        NOT NULL DEFAULT '',
    trace_id           text        NOT NULL DEFAULT '',
    started_at         timestamptz NOT NULL DEFAULT now(),
    finished_at        timestamptz,
    UNIQUE (delivery_id, attempt_no)
);

CREATE INDEX IF NOT EXISTS idx_webhook_delivery_attempts_delivery
    ON public.webhook_delivery_attempts (delivery_id, attempt_no);

CREATE TABLE IF NOT EXISTS public.webhook_fanout_offsets (
    lane         text        PRIMARY KEY,
    offset_id    bigint      NOT NULL DEFAULT 0,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    last_run_at  timestamptz,
    last_outcome text        NOT NULL DEFAULT '',
    last_error   text        NOT NULL DEFAULT ''
);

INSERT INTO public.webhook_fanout_offsets (lane, offset_id)
VALUES ('user', 0)
ON CONFLICT (lane) DO NOTHING;
