-- =====================================================
-- mission_no：只用 PostgreSQL sequence 发号，不建 trigger、不改列 DEFAULT。
-- 应用插入前 SELECT nextval('public.mission_no_seq')，列仍是 varchar(64) UNIQUE。
-- =====================================================

BEGIN;

CREATE SEQUENCE IF NOT EXISTS public.mission_no_seq;

ALTER SEQUENCE public.mission_no_seq OWNER TO gateai_codriver_rw;
GRANT USAGE, SELECT ON SEQUENCE public.mission_no_seq TO gateai_codriver_rw;

DROP TRIGGER IF EXISTS trg_mission_no ON public.missions;
DROP FUNCTION IF EXISTS public.trg_set_mission_no();
ALTER TABLE public.missions ALTER COLUMN mission_no DROP DEFAULT;

COMMENT ON COLUMN public.missions.mission_no IS
    'Sequence digits only. API formats as MIS-0001 like project_no → PRJ-0001.';

DO $$
DECLARE
    max_no bigint;
BEGIN
    SELECT COALESCE(MAX(mission_no::bigint), 0)
      INTO max_no
      FROM public.missions
     WHERE mission_no ~ '^[0-9]+$';
    EXECUTE format('ALTER SEQUENCE public.mission_no_seq RESTART WITH %s', max_no + 1);
END $$;

COMMIT;
