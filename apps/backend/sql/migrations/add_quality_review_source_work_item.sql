BEGIN;

-- 测试环境以 UUID 作为 work_items 主键基线；本地历史库可能仍是 varchar(36)。
-- 先备份并移除引用 work_items(id) 的外键，再统一主键、来源列以及所有
-- public.*.work_item_id 关联列为 UUID，最后恢复原外键。
CREATE TEMP TABLE _work_items_uuid_fk_backup (
    table_schema   text NOT NULL,
    table_name     text NOT NULL,
    constraint_name text NOT NULL,
    constraint_def  text NOT NULL,
    PRIMARY KEY (table_schema, table_name, constraint_name)
) ON COMMIT DROP;

INSERT INTO _work_items_uuid_fk_backup (table_schema, table_name, constraint_name, constraint_def)
SELECT child_ns.nspname, child.relname, fk.conname, pg_get_constraintdef(fk.oid, true)
FROM pg_constraint fk
JOIN pg_class child ON child.oid = fk.conrelid
JOIN pg_namespace child_ns ON child_ns.oid = child.relnamespace
WHERE fk.contype = 'f'
  AND fk.confrelid = 'public.work_items'::regclass;

CREATE TEMP TABLE _work_items_uuid_columns (
    table_schema text NOT NULL,
    table_name   text NOT NULL,
    column_name  text NOT NULL,
    PRIMARY KEY (table_schema, table_name, column_name)
) ON COMMIT DROP;

-- 已有外键引用列。
INSERT INTO _work_items_uuid_columns (table_schema, table_name, column_name)
SELECT DISTINCT child_ns.nspname, child.relname, attr.attname
FROM pg_constraint fk
JOIN pg_class child ON child.oid = fk.conrelid
JOIN pg_namespace child_ns ON child_ns.oid = child.relnamespace
JOIN LATERAL unnest(fk.conkey) AS key(attnum) ON true
JOIN pg_attribute attr ON attr.attrelid = child.oid AND attr.attnum = key.attnum
WHERE fk.contype = 'f'
  AND fk.confrelid = 'public.work_items'::regclass
ON CONFLICT DO NOTHING;

-- 历史库中 requirement_tasks/task_artifacts 等关联列可能尚未建外键。
INSERT INTO _work_items_uuid_columns (table_schema, table_name, column_name)
SELECT ns.nspname, relation.relname, attr.attname
FROM pg_attribute attr
JOIN pg_class relation ON relation.oid = attr.attrelid AND relation.relkind IN ('r', 'p')
JOIN pg_namespace ns ON ns.oid = relation.relnamespace
WHERE ns.nspname = 'public'
  AND attr.attname = 'work_item_id'
  AND attr.attnum > 0
  AND NOT attr.attisdropped
ON CONFLICT DO NOTHING;

DO $migration$
DECLARE
    fk record;
BEGIN
    FOR fk IN SELECT * FROM _work_items_uuid_fk_backup LOOP
        EXECUTE format(
            'ALTER TABLE %I.%I DROP CONSTRAINT %I',
            fk.table_schema,
            fk.table_name,
            fk.constraint_name
        );
    END LOOP;
END
$migration$;

DO $migration$
DECLARE
    current_type text;
    dependency record;
BEGIN
    SELECT format_type(a.atttypid, a.atttypmod)
    INTO current_type
    FROM pg_attribute a
    WHERE a.attrelid = 'public.work_items'::regclass
      AND a.attname = 'id'
      AND NOT a.attisdropped;

    IF current_type IS NULL THEN
        RAISE EXCEPTION 'public.work_items.id does not exist';
    END IF;

    IF current_type <> 'uuid' THEN
        ALTER TABLE public.work_items
            ALTER COLUMN id TYPE uuid USING id::text::uuid;
    END IF;

    IF NOT EXISTS (
        SELECT 1
        FROM pg_attribute a
        WHERE a.attrelid = 'public.work_items'::regclass
          AND a.attname = 'source_work_item_id'
          AND NOT a.attisdropped
    ) THEN
        ALTER TABLE public.work_items
            ADD COLUMN source_work_item_id uuid NULL;
    ELSE
        SELECT format_type(a.atttypid, a.atttypmod)
        INTO current_type
        FROM pg_attribute a
        WHERE a.attrelid = 'public.work_items'::regclass
          AND a.attname = 'source_work_item_id'
          AND NOT a.attisdropped;

        IF current_type <> 'uuid' THEN
            ALTER TABLE public.work_items
                ALTER COLUMN source_work_item_id TYPE uuid
                USING NULLIF(BTRIM(source_work_item_id::text), '')::uuid;
        END IF;
    END IF;

    FOR dependency IN SELECT * FROM _work_items_uuid_columns LOOP
        SELECT format_type(a.atttypid, a.atttypmod)
        INTO current_type
        FROM pg_attribute a
        JOIN pg_class relation ON relation.oid = a.attrelid
        JOIN pg_namespace ns ON ns.oid = relation.relnamespace
        WHERE ns.nspname = dependency.table_schema
          AND relation.relname = dependency.table_name
          AND a.attname = dependency.column_name
          AND NOT a.attisdropped;

        IF current_type <> 'uuid' THEN
            EXECUTE format(
                'ALTER TABLE %I.%I ALTER COLUMN %I TYPE uuid USING NULLIF(BTRIM(%I::text), '''')::uuid',
                dependency.table_schema,
                dependency.table_name,
                dependency.column_name,
                dependency.column_name
            );
        END IF;
    END LOOP;
END
$migration$;

DO $migration$
DECLARE
    fk record;
BEGIN
    FOR fk IN SELECT * FROM _work_items_uuid_fk_backup LOOP
        IF NOT EXISTS (
            SELECT 1
            FROM pg_constraint constraint_row
            WHERE constraint_row.conrelid = to_regclass(format('%I.%I', fk.table_schema, fk.table_name))
              AND constraint_row.conname = fk.constraint_name
        ) THEN
            EXECUTE format(
                'ALTER TABLE %I.%I ADD CONSTRAINT %I %s',
                fk.table_schema,
                fk.table_name,
                fk.constraint_name,
                fk.constraint_def
            );
        END IF;
    END LOOP;
END
$migration$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conname = 'work_items_source_work_item_id_fkey'
          AND conrelid = 'public.work_items'::regclass
    ) THEN
        ALTER TABLE public.work_items
            ADD CONSTRAINT work_items_source_work_item_id_fkey
            FOREIGN KEY (source_work_item_id) REFERENCES public.work_items(id);
    END IF;
END $$;

-- 第一版尚未发布：旧的聚合质量审查工作项不再参与新模型。
UPDATE public.work_items
SET deleted_at = COALESCE(deleted_at, now()), updated_at = now()
WHERE work_item_type = 'review'
  AND source_work_item_id IS NULL
  AND extra #>> '{review,reviewType}' = 'REQUIREMENT_QUALITY_REVIEW'
  AND deleted_at IS NULL;

DROP INDEX IF EXISTS public.uk_work_items_requirement_review_type;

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

CREATE INDEX IF NOT EXISTS idx_work_items_source_work_item_id
ON public.work_items (source_work_item_id)
WHERE source_work_item_id IS NOT NULL;

COMMIT;
