-- Query view space associations used by ViewSpacesModel and managed query view creation.
CREATE TABLE IF NOT EXISTS public.view_spaces (
    view_id    uuid        NOT NULL REFERENCES public.query_views (id) ON DELETE CASCADE,
    space_id   uuid        NOT NULL REFERENCES public.spaces (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (view_id, space_id)
);

-- A historical table can use different constraint/index names. Check its
-- catalog contract before recording this migration in the ledger.
DO $check$
DECLARE
    join_table regclass := 'public.view_spaces'::regclass;
    view_column smallint;
    space_column smallint;
    created_at_column smallint;
BEGIN
    SELECT attnum INTO view_column FROM pg_attribute
    WHERE attrelid = join_table AND attname = 'view_id' AND NOT attisdropped
      AND atttypid = 'uuid'::regtype AND attnotnull;
    SELECT attnum INTO space_column FROM pg_attribute
    WHERE attrelid = join_table AND attname = 'space_id' AND NOT attisdropped
      AND atttypid = 'uuid'::regtype AND attnotnull;
    SELECT attnum INTO created_at_column FROM pg_attribute
    WHERE attrelid = join_table AND attname = 'created_at' AND NOT attisdropped
      AND atttypid = 'timestamptz'::regtype;

    IF view_column IS NULL OR space_column IS NULL OR created_at_column IS NULL OR NOT EXISTS (
        SELECT 1 FROM pg_class WHERE oid = join_table AND relkind = 'r'
    ) THEN
        RAISE EXCEPTION 'public.view_spaces must be a table with non-null UUID view_id and space_id plus timestamptz created_at';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
        JOIN pg_am am ON am.oid = c.relam
        WHERE i.indrelid = join_table AND am.amname = 'btree'
          AND i.indisvalid AND i.indisunique AND i.indimmediate
          AND i.indpred IS NULL AND i.indnkeyatts = 2
          AND i.indkey[0] = view_column AND i.indkey[1] = space_column
    ) THEN
        RAISE EXCEPTION 'public.view_spaces needs a unique (view_id, space_id) index';
    END IF;

    IF EXISTS (
        SELECT 1
        FROM (VALUES (view_column, 'public.query_views'::regclass),
                     (space_column, 'public.spaces'::regclass)) AS expected(column_num, parent)
        JOIN pg_attribute a ON a.attrelid = expected.parent AND a.attname = 'id' AND NOT a.attisdropped
        WHERE NOT EXISTS (
            SELECT 1 FROM pg_constraint c
            WHERE c.conrelid = join_table AND c.contype = 'f' AND c.convalidated
              AND c.conkey = ARRAY[expected.column_num]
              AND c.confrelid = expected.parent AND c.confkey = ARRAY[a.attnum]
              AND c.confdeltype = 'c'
        )
    ) THEN
        RAISE EXCEPTION 'public.view_spaces needs validated cascading foreign keys to query_views(id) and spaces(id)';
    END IF;

    IF NOT EXISTS (
        SELECT 1 FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
        JOIN pg_am am ON am.oid = c.relam
        WHERE i.indrelid = join_table AND am.amname = 'btree'
          AND i.indisvalid AND i.indpred IS NULL AND i.indkey[0] = space_column
    ) THEN
        CREATE INDEX IF NOT EXISTS idx_view_spaces_space_id ON public.view_spaces (space_id);
    END IF;
END
$check$;
