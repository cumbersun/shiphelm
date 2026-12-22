BEGIN;

-- 历史部门级（USERS_GRANTS）升级为组织级；个人级（PRIVATE）保持不变。
UPDATE public.skills
SET visibility = 'PUBLIC',
    updated_at = NOW()
WHERE UPPER(COALESCE(visibility, 'PRIVATE')) = 'USERS_GRANTS';

DELETE FROM public.skill_grants;

DO $$
DECLARE
    constraint_name text;
BEGIN
    FOR constraint_name IN
        SELECT con.conname
        FROM pg_constraint con
        JOIN pg_class rel ON rel.oid = con.conrelid
        JOIN pg_namespace nsp ON nsp.oid = rel.relnamespace
        WHERE nsp.nspname = 'public'
          AND rel.relname = 'skills'
          AND con.contype = 'c'
          AND pg_get_constraintdef(con.oid) ILIKE '%visibility%'
    LOOP
        EXECUTE format('ALTER TABLE public.skills DROP CONSTRAINT %I', constraint_name);
    END LOOP;
END $$;

ALTER TABLE public.skills
    ADD CONSTRAINT skills_visibility_check
    CHECK (visibility IN ('PRIVATE', 'PUBLIC'));

COMMIT;
