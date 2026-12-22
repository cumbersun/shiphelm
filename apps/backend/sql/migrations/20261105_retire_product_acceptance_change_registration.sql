-- Retire the daily source/personnel invalidation chain. Keep its historical
-- tables and rows; weekly intake reads current sources at batch startup.
BEGIN;

DO $$
DECLARE target record;
BEGIN
 FOR target IN
  SELECT n.nspname AS schema_name,c.relname AS table_name,t.tgname AS trigger_name
  FROM pg_trigger t
  JOIN pg_class c ON c.oid=t.tgrelid
  JOIN pg_namespace n ON n.oid=c.relnamespace
  JOIN pg_proc p ON p.oid=t.tgfoid
  JOIN pg_namespace fn ON fn.oid=p.pronamespace
  WHERE NOT t.tgisinternal AND n.nspname='public' AND fn.nspname='public'
   AND p.proname IN ('product_acceptance_capture_identity','product_acceptance_capture_source')
 LOOP
  EXECUTE format('DROP TRIGGER %I ON %I.%I',target.trigger_name,target.schema_name,target.table_name);
 END LOOP;
END $$;

DROP FUNCTION IF EXISTS public.product_acceptance_capture_identity();
DROP FUNCTION IF EXISTS public.product_acceptance_capture_source();
DROP FUNCTION IF EXISTS public.product_acceptance_enqueue_identity(uuid);
DROP FUNCTION IF EXISTS public.product_acceptance_enqueue_source(uuid);

COMMIT;
