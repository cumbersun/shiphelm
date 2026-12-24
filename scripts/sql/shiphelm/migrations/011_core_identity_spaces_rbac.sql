-- ShipHelm v0.1 core baseline (011): identity extensions, spaces, business lines,
-- RBAC groups/permissions/role assignments, audit foundation, projects, and tags.
-- Idempotent and single-transaction compatible with scripts/sql/shiphelm/migrate.py.

-- ---------------------------------------------------------------------------
-- 1. users & roles incremental columns
-- ---------------------------------------------------------------------------
ALTER TABLE public.users
    ADD COLUMN IF NOT EXISTS avatar_url text;

ALTER TABLE public.roles
    ADD COLUMN IF NOT EXISTS category varchar(32);

INSERT INTO public.roles (role_key, name, description, status, sort_order)
VALUES ('OTHER', 'OTHER', 'Other', 'ACTIVE', 27)
ON CONFLICT (role_key) DO NOTHING;

-- ---------------------------------------------------------------------------
-- 2. spaces & business hierarchy
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.spaces (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        varchar(128) NOT NULL,
    description text        NOT NULL DEFAULT '',
    status      varchar(16) NOT NULL DEFAULT 'ACTIVE'
                CHECK (status IN ('ACTIVE', 'INACTIVE')),
    is_default  boolean     NOT NULL DEFAULT false,
    created_by  uuid        REFERENCES public.users (id),
    updated_by  uuid        REFERENCES public.users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz,
    extra       jsonb       NOT NULL DEFAULT '{}'::jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_spaces_name_active
    ON public.spaces (name)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_spaces_status
    ON public.spaces (status)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_spaces_default
    ON public.spaces (is_default)
    WHERE deleted_at IS NULL AND is_default = true;

CREATE TABLE IF NOT EXISTS public.business (
    id             uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    parent_id      uuid         REFERENCES public.business (id),
    name           varchar(128) NOT NULL,
    description    text         NOT NULL DEFAULT '',
    status         varchar(16)  NOT NULL DEFAULT 'ACTIVE'
                   CHECK (status IN ('ACTIVE', 'INACTIVE')),
    iteration_mode varchar(16)  NOT NULL DEFAULT 'none'
                   CHECK (iteration_mode IN ('week', 'biweek', 'none')),
    created_by     uuid         REFERENCES public.users (id),
    updated_by     uuid         REFERENCES public.users (id),
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    extra          jsonb        NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX IF NOT EXISTS idx_business_parent_id
    ON public.business (parent_id)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_business_parent_name
    ON public.business (name)
    WHERE parent_id IS NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uq_business_child_name
    ON public.business (parent_id, name)
    WHERE parent_id IS NOT NULL AND deleted_at IS NULL;

CREATE OR REPLACE FUNCTION public.fn_business_check_max_two_levels()
RETURNS trigger
LANGUAGE plpgsql
AS $fn$
<<check_levels>>
BEGIN
    IF NEW.parent_id IS NOT NULL THEN
        IF (SELECT parent_id FROM public.business WHERE id = NEW.parent_id AND deleted_at IS NULL) IS NOT NULL THEN
            RAISE EXCEPTION 'nested sub-business not allowed: parent % is itself a sub-business', NEW.parent_id
                USING ERRCODE = 'check_violation';
        END IF;
        IF NEW.parent_id = NEW.id THEN
            RAISE EXCEPTION 'business cannot reference itself as parent'
                USING ERRCODE = 'check_violation';
        END IF;
    END IF;
    RETURN NEW;
END check_levels;
$fn$;

DROP TRIGGER IF EXISTS trg_business_check_max_two_levels ON public.business;
CREATE TRIGGER trg_business_check_max_two_levels
    BEFORE INSERT OR UPDATE OF parent_id ON public.business
    FOR EACH ROW
    EXECUTE FUNCTION public.fn_business_check_max_two_levels();

CREATE TABLE IF NOT EXISTS public.space_business (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id      uuid        NOT NULL REFERENCES public.spaces (id),
    business_id   uuid        NOT NULL REFERENCES public.business (id),
    configured_by uuid        REFERENCES public.users (id),
    configured_at timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    created_by    uuid        REFERENCES public.users (id),
    updated_by    uuid        REFERENCES public.users (id),
    deleted_at    timestamptz,
    extra         jsonb       NOT NULL DEFAULT '{}'::jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_space_business_active
    ON public.space_business (space_id, business_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_space_business_space_active
    ON public.space_business (space_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_space_business_business_active
    ON public.space_business (business_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.parent_business_info (
    id            bigserial    PRIMARY KEY,
    business_id   varchar(64)  NOT NULL UNIQUE,
    business_name varchar(255) NOT NULL DEFAULT '',
    space_id      varchar(64)  NOT NULL DEFAULT '',
    space_name    varchar(255) NOT NULL DEFAULT '',
    date_created  timestamptz  NOT NULL DEFAULT now(),
    created_by    varchar(64)  NOT NULL DEFAULT '',
    date_updated  timestamptz  NOT NULL DEFAULT now(),
    updated_by    varchar(64)  NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_parent_business_info_space_id
    ON public.parent_business_info (space_id);

CREATE TABLE IF NOT EXISTS public.business_repositories (
    id          uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id uuid         NOT NULL REFERENCES public.business (id),
    repo_name   varchar(255) NOT NULL,
    repo_url    text         NOT NULL,
    dev_tags    jsonb        NOT NULL DEFAULT '[]'::jsonb,
    created_by  uuid         NULL,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    deleted_at  timestamptz  NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_business_repositories_business_url_active
    ON public.business_repositories (business_id, repo_url)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_business_repositories_business_active
    ON public.business_repositories (business_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.business_modules (
    id          uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid         NOT NULL REFERENCES public.spaces (id) ON DELETE CASCADE,
    business_id uuid         NOT NULL REFERENCES public.business (id) ON DELETE CASCADE,
    name        varchar(40)  NOT NULL,
    description varchar(200) NOT NULL DEFAULT '',
    status      varchar(16)  NOT NULL DEFAULT 'ACTIVE',
    version     bigint       NOT NULL DEFAULT 1,
    deleted_at  timestamptz,
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    updated_by  uuid         REFERENCES public.users (id),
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

-- ---------------------------------------------------------------------------
-- 3. RBAC: permission_groups, permission_items, user_groups, role_assignments
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.permission_groups (
    id             uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id       uuid         REFERENCES public.spaces (id),
    group_key      varchar(128) NOT NULL,
    name           varchar(128) NOT NULL,
    group_type     varchar(32)  NOT NULL DEFAULT 'CUSTOM',
    category       varchar(64),
    operation_type varchar(32),
    description    text         NOT NULL DEFAULT '',
    created_by     varchar(64)  NOT NULL DEFAULT '',
    updated_by     varchar(64)  NOT NULL DEFAULT '',
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_permission_groups_key_active
    ON public.permission_groups (group_key)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_permission_groups_type
    ON public.permission_groups (group_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.permission_items (
    id             uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    item_key       varchar(128) NOT NULL UNIQUE,
    name           varchar(128) NOT NULL,
    api_path       varchar(256) NOT NULL,
    http_method    varchar(16)  NOT NULL,
    resource_type  varchar(64)  NOT NULL,
    operation_type varchar(32)  NOT NULL,
    description    text         NOT NULL DEFAULT '',
    created_by     varchar(64)  NOT NULL DEFAULT '',
    updated_by     varchar(64)  NOT NULL DEFAULT '',
    created_at     timestamptz  NOT NULL DEFAULT now(),
    updated_at     timestamptz  NOT NULL DEFAULT now(),
    deleted_at     timestamptz,
    CONSTRAINT uk_permission_items_api_method UNIQUE (api_path, http_method)
);

CREATE INDEX IF NOT EXISTS idx_permission_items_resource_op
    ON public.permission_items (resource_type, operation_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.permission_group_items (
    id                 uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    group_id           uuid        NOT NULL REFERENCES public.permission_groups (id),
    permission_item_id uuid        NOT NULL REFERENCES public.permission_items (id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    deleted_at         timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS permission_group_items_active_key
    ON public.permission_group_items (group_id, permission_item_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_permission_group_items_item
    ON public.permission_group_items (permission_item_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.user_groups (
    id          uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid         REFERENCES public.spaces (id),
    name        varchar(128) NOT NULL,
    description text         NOT NULL DEFAULT '',
    group_type  varchar(32)  NOT NULL DEFAULT 'CUSTOM',
    created_by  varchar(64)  NOT NULL DEFAULT '',
    updated_by  varchar(64)  NOT NULL DEFAULT '',
    created_at  timestamptz  NOT NULL DEFAULT now(),
    updated_at  timestamptz  NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_user_groups_space_name_active
    ON public.user_groups (space_id, name)
    WHERE space_id IS NOT NULL AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_user_groups_space_type
    ON public.user_groups (space_id, group_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.user_group_members (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_group_id uuid        NOT NULL REFERENCES public.user_groups (id),
    user_id       uuid        NOT NULL REFERENCES public.users (id),
    joined_by     varchar(64) NOT NULL DEFAULT '',
    joined_at     timestamptz NOT NULL DEFAULT now(),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_ugm_group_user
    ON public.user_group_members (user_group_id, user_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_user_group_members_user_active
    ON public.user_group_members (user_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.role_assignments (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    role_type     varchar(32) NOT NULL,
    resource_id   uuid,
    user_group_id uuid        REFERENCES public.user_groups (id),
    granted_by    varchar(64) NOT NULL DEFAULT '',
    granted_at    timestamptz NOT NULL DEFAULT now(),
    expires_at    timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz
);

CREATE INDEX IF NOT EXISTS idx_role_assignments_group_role
    ON public.role_assignments (user_group_id, role_type)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_role_assignments_resource_role
    ON public.role_assignments (resource_id, role_type)
    WHERE deleted_at IS NULL AND resource_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.business_user_group_permissions (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    business_id         uuid        REFERENCES public.business (id),
    user_group_id       uuid        NOT NULL REFERENCES public.user_groups (id),
    permission_group_id uuid        REFERENCES public.permission_groups (id),
    granted_by          uuid        REFERENCES public.users (id),
    granted_at          timestamptz NOT NULL DEFAULT now(),
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    deleted_at          timestamptz
);

CREATE INDEX IF NOT EXISTS idx_bugp_user_group_active
    ON public.business_user_group_permissions (user_group_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_bugp_business_active
    ON public.business_user_group_permissions (business_id)
    WHERE deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- 4. Audit rules & logs (used at Backend startup and mutation middleware)
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS public.audit_rules (
    id                uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    method            varchar(16)  NOT NULL,
    path_pattern      varchar(256) NOT NULL,
    enabled           boolean      NOT NULL DEFAULT true,
    resource_type     varchar(64)  NOT NULL,
    action_type       varchar(128) NOT NULL,
    description       text,
    priority          integer      NOT NULL DEFAULT 100,
    field_extractors  jsonb        NOT NULL DEFAULT '[]'::jsonb,
    display_fields    jsonb        NOT NULL DEFAULT '[]'::jsonb,
    prev_state_config jsonb        NOT NULL DEFAULT '{}'::jsonb,
    created_at        timestamptz  NOT NULL DEFAULT now(),
    updated_at        timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT uk_audit_rules_method_path UNIQUE (method, path_pattern)
);

CREATE TABLE IF NOT EXISTS public.audit_logs (
    id            uuid         PRIMARY KEY DEFAULT gen_random_uuid(),
    resource_type varchar(64)  NOT NULL,
    resource_id   uuid,
    action_type   varchar(128) NOT NULL,
    actor_id      uuid,
    actor_name    varchar(128),
    actor_ip      varchar(64),
    prev_state    jsonb        NOT NULL DEFAULT '{}'::jsonb,
    context       jsonb        NOT NULL DEFAULT '{}'::jsonb,
    created_at    timestamptz  NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_resource_created
    ON public.audit_logs (resource_type, resource_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_logs_actor_created
    ON public.audit_logs (actor_id, created_at DESC);

-- ---------------------------------------------------------------------------
-- 5. Projects incremental columns, project members, relations, risks & tags
-- ---------------------------------------------------------------------------
CREATE SEQUENCE IF NOT EXISTS public.project_no_seq;

ALTER TABLE public.projects
    ADD COLUMN IF NOT EXISTS project_no            bigint      DEFAULT nextval('public.project_no_seq'),
    ADD COLUMN IF NOT EXISTS project_code          varchar(64),
    ADD COLUMN IF NOT EXISTS project_source        varchar(64),
    ADD COLUMN IF NOT EXISTS fiscal_quarter        varchar(32),
    ADD COLUMN IF NOT EXISTS background            text,
    ADD COLUMN IF NOT EXISTS include_scope         text,
    ADD COLUMN IF NOT EXISTS exclude_scope         text,
    ADD COLUMN IF NOT EXISTS business_goal         text,
    ADD COLUMN IF NOT EXISTS positioning           text,
    ADD COLUMN IF NOT EXISTS lead_business_id      uuid        REFERENCES public.business (id),
    ADD COLUMN IF NOT EXISTS benefit_achievement   text,
    ADD COLUMN IF NOT EXISTS health_status         varchar(32),
    ADD COLUMN IF NOT EXISTS project_level         varchar(32),
    ADD COLUMN IF NOT EXISTS progress_description  text,
    ADD COLUMN IF NOT EXISTS space_id              uuid        REFERENCES public.spaces (id),
    ADD COLUMN IF NOT EXISTS business_id           uuid        REFERENCES public.business (id),
    ADD COLUMN IF NOT EXISTS project_type          varchar(32) NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS priority              varchar(16) NOT NULL DEFAULT 'P2',
    ADD COLUMN IF NOT EXISTS planned_delivery_date date,
    ADD COLUMN IF NOT EXISTS planned_closed_date   date,
    ADD COLUMN IF NOT EXISTS approval_date         date,
    ADD COLUMN IF NOT EXISTS closed_date           date;

ALTER TABLE public.projects
    DROP CONSTRAINT IF EXISTS projects_status_check;

ALTER TABLE public.projects
    ADD CONSTRAINT projects_status_check
    CHECK (status IN ('TODO', 'DOING', 'DONE', 'planning', 'design', 'in_progress', 'completed', 'archived', 'cancelled'));

CREATE INDEX IF NOT EXISTS idx_projects_space_id
    ON public.projects (space_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_projects_business_id
    ON public.projects (business_id)
    WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_projects_project_no
    ON public.projects (project_no)
    WHERE project_no IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.project_members (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid        NOT NULL REFERENCES public.projects (id),
    user_id     uuid        NOT NULL REFERENCES public.users (id),
    role_id     uuid        NOT NULL REFERENCES public.roles (id),
    member_type varchar(20) NOT NULL DEFAULT 'PARTICIPANT'
                CHECK (member_type IN ('OWNER', 'PARTICIPANT', 'WATCHER')),
    is_primary  boolean     NOT NULL DEFAULT false,
    joined_at   timestamptz NOT NULL DEFAULT now(),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    created_by  uuid        REFERENCES public.users (id),
    updated_by  uuid        REFERENCES public.users (id),
    deleted_at  timestamptz,
    extra       jsonb       NOT NULL DEFAULT '{}'::jsonb
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_project_members_active
    ON public.project_members (project_id, user_id, member_type, role_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_project_members_project_active
    ON public.project_members (project_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_project_members_user_type_active
    ON public.project_members (user_id, member_type)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.project_role_instances (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  uuid        NOT NULL REFERENCES public.projects (id),
    member_type varchar(20) NOT NULL DEFAULT 'PARTICIPANT'
                CHECK (member_type IN ('OWNER', 'PARTICIPANT', 'WATCHER')),
    role_key    varchar(64) NOT NULL,
    created_by  uuid        REFERENCES public.users (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    deleted_at  timestamptz
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_project_role_instances_active
    ON public.project_role_instances (project_id, member_type, role_key)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.project_business (
    project_id  uuid        NOT NULL REFERENCES public.projects (id),
    business_id uuid        NOT NULL REFERENCES public.business (id),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, business_id)
);

CREATE INDEX IF NOT EXISTS idx_project_business_bid
    ON public.project_business (business_id);

CREATE TABLE IF NOT EXISTS public.project_collaboration_businesses (
    project_id             uuid        NOT NULL REFERENCES public.projects (id),
    business_id            uuid        NOT NULL REFERENCES public.business (id),
    business_name_snapshot text        NOT NULL DEFAULT '',
    roles                  jsonb       NOT NULL DEFAULT '[]'::jsonb
                           CHECK (jsonb_typeof(roles) = 'array'),
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project_id, business_id)
);

CREATE TABLE IF NOT EXISTS public.project_relations (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id    uuid        NOT NULL REFERENCES public.projects (id),
    target_id     uuid        NOT NULL REFERENCES public.projects (id),
    relation_type text[]      NOT NULL DEFAULT '{}',
    created_by    uuid        REFERENCES public.users (id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz
);

CREATE INDEX IF NOT EXISTS idx_project_relations_project_active
    ON public.project_relations (project_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_project_relations_target_active
    ON public.project_relations (target_id)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.project_risks (
    id                uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id        uuid        NOT NULL REFERENCES public.projects (id),
    risk_description  text        NOT NULL,
    owner_user_id     uuid        NOT NULL REFERENCES public.users (id),
    risk_level        integer     NOT NULL DEFAULT 1,
    submission_source varchar(64) NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    created_by        uuid        REFERENCES public.users (id),
    updated_by        uuid        REFERENCES public.users (id),
    deleted_at        timestamptz
);

CREATE INDEX IF NOT EXISTS idx_project_risks_project_active
    ON public.project_risks (project_id, created_at DESC)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.tags (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id   uuid        NULL REFERENCES public.spaces (id),
    name       varchar(32) NOT NULL,
    code       varchar(64) NULL,
    kind       varchar(16) NOT NULL DEFAULT 'CUSTOM',
    created_by uuid        NULL REFERENCES public.users (id),
    updated_by uuid        NULL REFERENCES public.users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz NULL,
    CONSTRAINT tags_kind_check CHECK (kind IN ('SYSTEM', 'CUSTOM')),
    CONSTRAINT tags_space_kind_check CHECK (
        (kind = 'SYSTEM' AND space_id IS NULL) OR
        (kind = 'CUSTOM' AND space_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_system_name_active
    ON public.tags (name)
    WHERE deleted_at IS NULL AND kind = 'SYSTEM' AND space_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_space_custom_name_active
    ON public.tags (space_id, name)
    WHERE deleted_at IS NULL AND kind = 'CUSTOM';

CREATE INDEX IF NOT EXISTS idx_tags_space_kind
    ON public.tags (space_id, kind)
    WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS public.tag_business_mapping (
    id          bigserial PRIMARY KEY,
    tag_id      uuid      NOT NULL REFERENCES public.tags (id),
    business_id uuid      NOT NULL REFERENCES public.business (id),
    CONSTRAINT uk_tag_business_mapping UNIQUE (tag_id, business_id)
);

CREATE TABLE IF NOT EXISTS public.project_tags (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id uuid        NOT NULL REFERENCES public.projects (id),
    tag_id     uuid        NOT NULL REFERENCES public.tags (id),
    created_by uuid        NULL REFERENCES public.users (id),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_project_tags_active
    ON public.project_tags (project_id, tag_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_project_tags_tag
    ON public.project_tags (tag_id)
    WHERE deleted_at IS NULL;
