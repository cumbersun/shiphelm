-- Collaboration business lines used by the Bug list and detail models.
CREATE TABLE IF NOT EXISTS public.bug_business (
    bug_id      uuid NOT NULL REFERENCES public.bugs (id) ON DELETE CASCADE,
    business_id uuid NOT NULL REFERENCES public.business (id) ON DELETE CASCADE,
    PRIMARY KEY (bug_id, business_id)
);

-- A historical table can use different constraint/index names. Check its
-- catalog contract before recording this migration in the ledger.
DO $check$
DECLARE
    join_table regclass := 'public.bug_business'::regclass;
    bug_column smallint;
    business_column smallint;
BEGIN
    SELECT attnum INTO bug_column FROM pg_attribute
    WHERE attrelid = join_table AND attname = 'bug_id' AND NOT attisdropped
      AND atttypid = 'uuid'::regtype AND attnotnull;
    SELECT attnum INTO business_column FROM pg_attribute
    WHERE attrelid = join_table AND attname = 'business_id' AND NOT attisdropped
      AND atttypid = 'uuid'::regtype AND attnotnull;

    IF bug_column IS NULL OR business_column IS NULL OR NOT EXISTS (
        SELECT 1 FROM pg_class WHERE oid = join_table AND relkind = 'r'
    ) THEN
        RAISE EXCEPTION 'public.bug_business must be a table with non-null UUID business_id and bug_id';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
        JOIN pg_am am ON am.oid = c.relam
        WHERE i.indrelid = join_table AND am.amname = 'btree'
          AND i.indisvalid AND i.indisunique AND i.indimmediate
          AND i.indpred IS NULL AND i.indnkeyatts = 2
          AND i.indkey[0] = bug_column AND i.indkey[1] = business_column
    ) THEN
        RAISE EXCEPTION 'public.bug_business needs a unique (bug_id, business_id) index';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM (VALUES (bug_column, 'public.bugs'::regclass),
                     (business_column, 'public.business'::regclass)) AS expected(column_num, parent)
        JOIN pg_attribute a ON a.attrelid = expected.parent AND a.attname = 'id' AND NOT a.attisdropped
        WHERE NOT EXISTS (
            SELECT 1 FROM pg_constraint c
            WHERE c.conrelid = join_table AND c.contype = 'f' AND c.convalidated
              AND c.conkey = ARRAY[expected.column_num]
              AND c.confrelid = expected.parent AND c.confkey = ARRAY[a.attnum]
              AND c.confdeltype = 'c'
        )
    ) THEN
        RAISE EXCEPTION 'public.bug_business needs validated cascading foreign keys to bugs(id) and business(id)';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
        JOIN pg_am am ON am.oid = c.relam
        WHERE i.indrelid = join_table AND am.amname = 'btree'
          AND i.indisvalid AND i.indpred IS NULL AND i.indkey[0] = business_column
    ) THEN
        CREATE INDEX idx_bug_business_business_id ON public.bug_business (business_id);
    END IF;
END
$check$;
