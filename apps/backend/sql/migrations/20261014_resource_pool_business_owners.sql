-- Store Owner against the first-level business line, independently of the
-- second- or third-level line used to bind a person into the resource pool.
DO $$
BEGIN
    IF to_regclass('public.resource_pool_business_owners') IS NULL THEN
        ALTER TABLE public.resource_pool_businesses
            ADD COLUMN IF NOT EXISTS is_owner BOOLEAN NOT NULL DEFAULT false;

        -- Convert the previous profile-level Owner marker into each bound line,
        -- then collapse those bindings to their first-level ancestor below.
        UPDATE public.resource_pool_businesses AS rb
           SET is_owner = rp.is_owner
          FROM public.resource_pool_profiles AS rp
         WHERE rp.user_id = rb.user_id
           AND rp.is_owner IS TRUE;

        CREATE TABLE public.resource_pool_business_owners (
            user_id     UUID NOT NULL REFERENCES public.users(id) ON DELETE CASCADE,
            business_id UUID NOT NULL REFERENCES public.business(id) ON DELETE CASCADE,
            created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
            updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
            updated_by  UUID REFERENCES public.users(id),
            PRIMARY KEY (user_id, business_id)
        );

        CREATE INDEX idx_resource_pool_business_owners_business
            ON public.resource_pool_business_owners (business_id);

        WITH RECURSIVE business_ancestors AS (
            SELECT rb.user_id,
                   b.id AS bound_business_id,
                   b.id AS ancestor_business_id,
                   b.parent_id,
                   ARRAY[b.id]::UUID[] AS path
              FROM public.resource_pool_businesses rb
              JOIN public.business b ON b.id = rb.business_id AND b.deleted_at IS NULL
             WHERE rb.is_owner IS TRUE
            UNION ALL
            SELECT ancestors.user_id,
                   ancestors.bound_business_id,
                   parent.id,
                   parent.parent_id,
                   ancestors.path || parent.id
              FROM business_ancestors ancestors
              JOIN public.business parent
                ON parent.id = ancestors.parent_id
               AND parent.deleted_at IS NULL
             WHERE NOT parent.id = ANY(ancestors.path)
        ), first_level_owners AS (
            SELECT DISTINCT user_id, ancestor_business_id AS business_id
              FROM business_ancestors ancestors
             WHERE ancestors.parent_id IS NULL
                OR NOT EXISTS (
                    SELECT 1 FROM public.business parent
                     WHERE parent.id = ancestors.parent_id
                       AND parent.deleted_at IS NULL
                )
        )
        INSERT INTO public.resource_pool_business_owners (user_id, business_id)
        SELECT user_id, business_id FROM first_level_owners
        ON CONFLICT (user_id, business_id) DO NOTHING;
    END IF;
END $$;

ALTER TABLE public.resource_pool_businesses DROP COLUMN IF EXISTS is_owner;
