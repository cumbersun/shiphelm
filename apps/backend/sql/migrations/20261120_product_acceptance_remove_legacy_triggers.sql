-- Remove only retired acceptance triggers/functions; preserve FK/CHECK/UNIQUE.
-- No triggers or functions are created. Safe to repeat on the production seven-table schema.
BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '60s';
DO $$
DECLARE item record;
BEGIN
    FOR item IN
        SELECT n.nspname, c.relname, t.tgname
        FROM pg_trigger t
        JOIN pg_class c ON c.oid=t.tgrelid
        JOIN pg_namespace n ON n.oid=c.relnamespace
        JOIN pg_proc p ON p.oid=t.tgfoid
        JOIN pg_namespace f ON f.oid=p.pronamespace
        WHERE NOT t.tgisinternal AND n.nspname='public' AND f.nspname='public'
          AND p.proname LIKE 'product\_acceptance\_%' ESCAPE '\'
    LOOP
        EXECUTE format('DROP TRIGGER %I ON %I.%I',item.tgname,item.nspname,item.relname);
    END LOOP;
    FOR item IN
        SELECT p.oid::regprocedure AS identity
        FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace
        WHERE n.nspname='public' AND p.proname LIKE 'product\_acceptance\_%' ESCAPE '\'
          AND p.prorettype='trigger'::regtype
    LOOP
        EXECUTE format('DROP FUNCTION %s RESTRICT',item.identity);
    END LOOP;
END $$;
COMMIT;
