-- Consolidated resource-pool schema, migrations, and role inventory report.
-- Execute with psql. The report precedes USER_ROLES so it captures conflicts before consolidation.

-- BEGIN SECTION: FOUNDATION
-- REQ-5211 Epic 1: resource-pool database foundation.
-- The migration is intentionally idempotent. It creates no legacy permission
-- grants and does not mutate users, role assignments, or space_business. It
-- only seeds the PRD fallback role when that exact role key is absent.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- Role assignments use public.roles + public.user_roles. Legacy role columns
-- are migrated and removed in USER_ROLES; no resource-pool role catalog is kept.
-- OTHER is the canonical fallback role used by the PRD role mapping. Keep it in
-- the shared roles table so the resource-pool options endpoint can return it.
INSERT INTO public.roles (role_key, name, description, status, sort_order)
VALUES ('OTHER', 'OTHER', '其他', 'ACTIVE', 27)
ON CONFLICT (role_key) DO NOTHING;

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
UPDATE public.resource_pool_sync_runs
   SET scheduled_day = (created_at AT TIME ZONE 'Asia/Shanghai')::date
 WHERE scheduled_day IS NULL;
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

-- Normalize sync values from the initial draft before reinstalling sync checks.
DO $$
BEGIN
    IF to_regclass('public.resource_pool_sync_runs') IS NOT NULL THEN
        ALTER TABLE public.resource_pool_sync_runs
            DROP CONSTRAINT IF EXISTS ck_resource_pool_sync_runs_trigger,
            DROP CONSTRAINT IF EXISTS ck_resource_pool_sync_runs_status;
        UPDATE public.resource_pool_sync_runs
           SET trigger = lower(trigger), status = lower(status);
        ALTER TABLE public.resource_pool_sync_runs
            ALTER COLUMN status SET DEFAULT 'queued';
    END IF;
END $$;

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

-- Preserve every existing single-module assignment as the first ordered module.
INSERT INTO public.resource_pool_profile_modules (
    user_id, module_id, position, created_at, updated_at, updated_by
)
SELECT user_id, module_id, 0, created_at, updated_at, updated_by
FROM public.resource_pool_profiles
WHERE module_id IS NOT NULL
ON CONFLICT (user_id, module_id) DO NOTHING;
-- END SECTION: MULTIPLE_MODULES

-- BEGIN SECTION: ROLE_MIGRATION_REPORT
-- REQ-5211: read-only inventory of active platform role bindings and Owner scope.
-- This report reads the canonical public.roles + public.user_roles relationship.

WITH role_inventory AS (
    SELECT
        u.id AS user_id,
        ur.role_id,
        r.role_key,
        r.name AS role_name
    FROM public.users u
    LEFT JOIN public.user_roles ur
      ON ur.user_id = u.id
     AND ur.deleted_at IS NULL
    LEFT JOIN public.roles r
      ON r.id = ur.role_id
     AND r.deleted_at IS NULL
), role_summary AS (
    SELECT
        user_id,
        string_agg(DISTINCT role_key, ', ' ORDER BY role_key)
            FILTER (WHERE role_key IS NOT NULL AND btrim(role_key) <> '') AS legacy_roles,
        string_agg(DISTINCT role_key, ', ' ORDER BY role_key)
            FILTER (WHERE role_key IS NOT NULL AND btrim(role_key) <> '') AS mapped_roles,
        count(*) FILTER (WHERE role_id IS NOT NULL) AS role_rows,
        count(DISTINCT role_key) FILTER (WHERE role_key IS NOT NULL) AS mapped_role_count
    FROM role_inventory
    GROUP BY user_id
), owner_scope AS (
    SELECT
        ugm.user_id,
        string_agg(DISTINCT sa.resource_id::text, ', ' ORDER BY sa.resource_id::text)
            FILTER (WHERE sa.resource_id IS NOT NULL) AS owner_space_ids,
        count(DISTINCT sa.resource_id) FILTER (WHERE sa.resource_id IS NOT NULL) AS owner_space_count
    FROM public.role_assignments ra
    JOIN public.user_group_members ugm
      ON ugm.user_group_id = ra.user_group_id
     AND ugm.deleted_at IS NULL
    LEFT JOIN public.user_group_members admin_member
      ON admin_member.user_id = ugm.user_id
     AND admin_member.deleted_at IS NULL
    LEFT JOIN public.role_assignments sa
      ON sa.user_group_id = admin_member.user_group_id
     AND sa.role_type = 'SPACE_ADMIN'
     AND sa.resource_id IS NOT NULL
     AND sa.deleted_at IS NULL
    WHERE ra.role_type = 'OWNER'
      AND ra.resource_id IS NULL
      AND ra.deleted_at IS NULL
    GROUP BY ugm.user_id
)
SELECT
    'role_inventory'::text AS report_type,
    rs.user_id,
    rs.legacy_roles,
    rs.mapped_roles,
    rs.role_rows,
    (rs.mapped_role_count > 1) AS has_conflicting_roles,
    NULL::text AS owner_space_ids,
    NULL::bigint AS owner_space_count,
    NULL::text AS owner_scope_status
FROM role_summary rs

UNION ALL

SELECT
    'owner_scope'::text AS report_type,
    os.user_id,
    NULL::text AS legacy_roles,
    NULL::text AS mapped_roles,
    NULL::bigint AS role_rows,
    false AS has_conflicting_roles,
    os.owner_space_ids,
    os.owner_space_count,
    CASE
        WHEN os.owner_space_count = 1 THEN 'single_space'
        WHEN os.owner_space_count > 1 THEN 'ambiguous_multiple_spaces'
        ELSE 'no_space_scope'
    END AS owner_scope_status
FROM owner_scope os

ORDER BY report_type, user_id;
-- END SECTION: ROLE_MIGRATION_REPORT

-- BEGIN SECTION: USER_ROLES
-- Make public.roles + public.user_roles the single role catalog and assignment source.
-- Preserve the current resource-pool effective role before dropping its duplicate fields.
-- These aliases replace the old resource_pool_roles catalog during migration only.
DO $$
DECLARE
    unmapped_codes TEXT;
BEGIN
    IF to_regclass('public.resource_pool_profiles') IS NOT NULL
       AND EXISTS (
           SELECT 1 FROM information_schema.columns
           WHERE table_schema = 'public' AND table_name = 'resource_pool_profiles'
             AND column_name = 'synced_role_code'
       ) THEN
        WITH role_aliases(alias_code, role_code) AS (
            VALUES
                ('PM', 'PMO'), ('PDO', 'PD'), ('API', 'BE'), ('TP', 'BE'),
                ('Engine', 'ENGINE'), ('DEV', 'RD'), ('QCO', 'QC'),
                ('UXO', 'Design'), ('VISUAL', 'Design'), ('DESIGN', 'Design'),
                ('UI', 'Design'), ('CD', 'Design'), ('HRBP', 'HR'),
                ('Admin', 'ADMIN'), ('TO', 'OTHER'), ('TST', 'OTHER'),
                ('OWNER', 'OTHER'), ('ONCALL', 'OTHER'), ('WATCHER', 'OTHER')
        ), effective_roles AS (
            SELECT user_id,
                   CASE WHEN role_overridden THEN override_role_code ELSE synced_role_code END AS role_code
            FROM public.resource_pool_profiles
        ), mapped_roles AS (
            SELECT e.user_id, e.role_code, matched.role_id
            FROM effective_roles e
            LEFT JOIN LATERAL (
                SELECT r.id AS role_id
                FROM public.roles r
                WHERE r.deleted_at IS NULL
                  AND r.status = 'ACTIVE'
                  AND (
                      lower(trim(r.role_key)) = lower(trim(e.role_code))
                      OR lower(trim(r.name)) = lower(trim(e.role_code))
                      OR EXISTS (
                          SELECT 1
                          FROM role_aliases legacy_alias
                          WHERE lower(trim(legacy_alias.role_code)) = lower(trim(e.role_code))
                            AND (
                                lower(trim(r.role_key)) = lower(trim(legacy_alias.alias_code))
                                OR lower(trim(r.name)) = lower(trim(legacy_alias.alias_code))
                            )
                      )
                  )
                ORDER BY CASE
                    WHEN lower(trim(r.role_key)) = lower(trim(e.role_code)) THEN 0
                    WHEN lower(trim(r.name)) = lower(trim(e.role_code)) THEN 1
                    ELSE 2
                END, r.sort_order ASC, r.created_at DESC, r.id ASC
                LIMIT 1
            ) matched ON TRUE
            WHERE e.role_code IS NOT NULL
        )
        SELECT string_agg(DISTINCT role_code, ', ' ORDER BY role_code)
          INTO unmapped_codes
          FROM mapped_roles
         WHERE role_id IS NULL;

        IF unmapped_codes IS NOT NULL THEN
            RAISE EXCEPTION 'cannot migrate resource-pool role codes to active roles: %', unmapped_codes;
        END IF;

        UPDATE public.user_roles ur
           SET deleted_at = now(), updated_at = now()
         WHERE ur.deleted_at IS NULL
           AND ur.user_id IN (
               SELECT p.user_id
               FROM public.resource_pool_profiles p
               WHERE (p.role_overridden AND p.override_role_code IS NULL)
                  OR (CASE WHEN p.role_overridden THEN p.override_role_code ELSE p.synced_role_code END) IS NOT NULL
           );

        WITH role_aliases(alias_code, role_code) AS (
            VALUES
                ('PM', 'PMO'), ('PDO', 'PD'), ('API', 'BE'), ('TP', 'BE'),
                ('Engine', 'ENGINE'), ('DEV', 'RD'), ('QCO', 'QC'),
                ('UXO', 'Design'), ('VISUAL', 'Design'), ('DESIGN', 'Design'),
                ('UI', 'Design'), ('CD', 'Design'), ('HRBP', 'HR'),
                ('Admin', 'ADMIN'), ('TO', 'OTHER'), ('TST', 'OTHER'),
                ('OWNER', 'OTHER'), ('ONCALL', 'OTHER'), ('WATCHER', 'OTHER')
        ), effective_roles AS (
            SELECT user_id,
                   CASE WHEN role_overridden THEN override_role_code ELSE synced_role_code END AS role_code
            FROM public.resource_pool_profiles
        ), mapped_roles AS (
            SELECT e.user_id, matched.role_id
            FROM effective_roles e
            JOIN LATERAL (
                SELECT r.id AS role_id
                FROM public.roles r
                WHERE r.deleted_at IS NULL
                  AND r.status = 'ACTIVE'
                  AND (
                      lower(trim(r.role_key)) = lower(trim(e.role_code))
                      OR lower(trim(r.name)) = lower(trim(e.role_code))
                      OR EXISTS (
                          SELECT 1
                          FROM role_aliases legacy_alias
                          WHERE lower(trim(legacy_alias.role_code)) = lower(trim(e.role_code))
                            AND (
                                lower(trim(r.role_key)) = lower(trim(legacy_alias.alias_code))
                                OR lower(trim(r.name)) = lower(trim(legacy_alias.alias_code))
                            )
                      )
                  )
                ORDER BY CASE
                    WHEN lower(trim(r.role_key)) = lower(trim(e.role_code)) THEN 0
                    WHEN lower(trim(r.name)) = lower(trim(e.role_code)) THEN 1
                    ELSE 2
                END, r.sort_order ASC, r.created_at DESC, r.id ASC
                LIMIT 1
            ) matched ON TRUE
            WHERE e.role_code IS NOT NULL
        ), latest_existing AS (
            SELECT DISTINCT ON (ur.user_id, ur.role_id) ur.id, ur.user_id, ur.role_id
            FROM public.user_roles ur
            JOIN mapped_roles m ON m.user_id = ur.user_id AND m.role_id = ur.role_id
            ORDER BY ur.user_id, ur.role_id, ur.created_at DESC NULLS LAST, ur.id DESC
        )
        UPDATE public.user_roles ur
           SET deleted_at = NULL, updated_at = now()
          FROM latest_existing existing
         WHERE ur.id = existing.id;

        WITH role_aliases(alias_code, role_code) AS (
            VALUES
                ('PM', 'PMO'), ('PDO', 'PD'), ('API', 'BE'), ('TP', 'BE'),
                ('Engine', 'ENGINE'), ('DEV', 'RD'), ('QCO', 'QC'),
                ('UXO', 'Design'), ('VISUAL', 'Design'), ('DESIGN', 'Design'),
                ('UI', 'Design'), ('CD', 'Design'), ('HRBP', 'HR'),
                ('Admin', 'ADMIN'), ('TO', 'OTHER'), ('TST', 'OTHER'),
                ('OWNER', 'OTHER'), ('ONCALL', 'OTHER'), ('WATCHER', 'OTHER')
        ), effective_roles AS (
            SELECT user_id,
                   CASE WHEN role_overridden THEN override_role_code ELSE synced_role_code END AS role_code
            FROM public.resource_pool_profiles
        ), mapped_roles AS (
            SELECT e.user_id, matched.role_id
            FROM effective_roles e
            JOIN LATERAL (
                SELECT r.id AS role_id
                FROM public.roles r
                WHERE r.deleted_at IS NULL
                  AND r.status = 'ACTIVE'
                  AND (
                      lower(trim(r.role_key)) = lower(trim(e.role_code))
                      OR lower(trim(r.name)) = lower(trim(e.role_code))
                      OR EXISTS (
                          SELECT 1
                          FROM role_aliases legacy_alias
                          WHERE lower(trim(legacy_alias.role_code)) = lower(trim(e.role_code))
                            AND (
                                lower(trim(r.role_key)) = lower(trim(legacy_alias.alias_code))
                                OR lower(trim(r.name)) = lower(trim(legacy_alias.alias_code))
                            )
                      )
                  )
                ORDER BY CASE
                    WHEN lower(trim(r.role_key)) = lower(trim(e.role_code)) THEN 0
                    WHEN lower(trim(r.name)) = lower(trim(e.role_code)) THEN 1
                    ELSE 2
                END, r.sort_order ASC, r.created_at DESC, r.id ASC
                LIMIT 1
            ) matched ON TRUE
            WHERE e.role_code IS NOT NULL
        )
        INSERT INTO public.user_roles (id, user_id, role_id)
        SELECT gen_random_uuid(), m.user_id, m.role_id
        FROM mapped_roles m
        WHERE NOT EXISTS (
            SELECT 1 FROM public.user_roles ur
            WHERE ur.user_id = m.user_id AND ur.role_id = m.role_id
        );

    END IF;

    IF to_regclass('public.resource_pool_profiles') IS NOT NULL THEN
        ALTER TABLE public.resource_pool_profiles
            DROP COLUMN IF EXISTS synced_role_code,
            DROP COLUMN IF EXISTS role_overridden,
            DROP COLUMN IF EXISTS override_role_code;
    END IF;

    DROP TABLE IF EXISTS public.resource_pool_roles;
END $$;
-- END SECTION: USER_ROLES
