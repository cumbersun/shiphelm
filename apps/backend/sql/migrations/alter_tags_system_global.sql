-- Collapse per-space SYSTEM tags into one global row (space_id NULL).
-- Safe to re-run. Spec: docs/product/标签功能/技术方案.md

ALTER TABLE public.tags ALTER COLUMN space_id DROP NOT NULL;

ALTER TABLE public.tags DROP CONSTRAINT IF EXISTS tags_space_kind_check;
ALTER TABLE public.tags DROP CONSTRAINT IF EXISTS tags_name_lower_check;

DROP INDEX IF EXISTS public.uk_tags_space_name_active;

WITH canonical AS (
    SELECT DISTINCT ON (name) id, name
    FROM public.tags
    WHERE kind = 'SYSTEM' AND deleted_at IS NULL
    ORDER BY name, created_at ASC, id ASC
)
UPDATE public.requirement_tags rt
SET tag_id = c.id
FROM public.tags t
JOIN canonical c ON c.name = t.name
WHERE rt.tag_id = t.id
  AND t.kind = 'SYSTEM'
  AND t.id <> c.id
  AND rt.deleted_at IS NULL;

DO $$
BEGIN
    IF to_regclass('public.bug_tags') IS NOT NULL THEN
        WITH canonical AS (
            SELECT DISTINCT ON (name) id, name
            FROM public.tags
            WHERE kind = 'SYSTEM' AND deleted_at IS NULL
            ORDER BY name, created_at ASC, id ASC
        )
        UPDATE public.bug_tags bt
        SET tag_id = c.id
        FROM public.tags t
        JOIN canonical c ON c.name = t.name
        WHERE bt.tag_id = t.id
          AND t.kind = 'SYSTEM'
          AND t.id <> c.id
          AND bt.deleted_at IS NULL;
    END IF;
END $$;

WITH canonical AS (
    SELECT DISTINCT ON (name) id, name
    FROM public.tags
    WHERE kind = 'SYSTEM' AND deleted_at IS NULL
    ORDER BY name, created_at ASC, id ASC
)
UPDATE public.tags t
SET deleted_at = now(), updated_at = now()
FROM canonical c
WHERE t.kind = 'SYSTEM'
  AND t.deleted_at IS NULL
  AND t.name = c.name
  AND t.id <> c.id;

UPDATE public.tags
SET space_id = NULL, updated_at = now()
WHERE kind = 'SYSTEM' AND deleted_at IS NULL AND space_id IS NOT NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_system_name_active
    ON public.tags (name)
    WHERE deleted_at IS NULL AND kind = 'SYSTEM' AND space_id IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS uk_tags_space_custom_name_active
    ON public.tags (space_id, name)
    WHERE deleted_at IS NULL AND kind = 'CUSTOM';

ALTER TABLE public.tags
    ADD CONSTRAINT tags_space_kind_check CHECK (
        (kind = 'SYSTEM' AND space_id IS NULL) OR
        (kind = 'CUSTOM' AND space_id IS NOT NULL)
    );
