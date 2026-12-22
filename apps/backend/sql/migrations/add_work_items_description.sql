BEGIN;

-- WorkItems.Description is read by the generated model and requirement-search
-- aggregation. Older work_items deployments predate this field.
ALTER TABLE public.work_items
    ADD COLUMN IF NOT EXISTS description TEXT;

UPDATE public.work_items
SET description = ''
WHERE description IS NULL;

ALTER TABLE public.work_items
    ALTER COLUMN description SET DEFAULT '',
    ALTER COLUMN description SET NOT NULL;

COMMIT;
