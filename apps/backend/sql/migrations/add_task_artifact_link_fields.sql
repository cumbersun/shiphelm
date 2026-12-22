BEGIN;

-- Link artifacts are stored in task_artifacts as metadata-only rows.
-- Older deployments only had file-backed artifacts, so keep existing rows as FILE.
ALTER TABLE public.task_artifacts
    ADD COLUMN IF NOT EXISTS artifact_kind VARCHAR(16) NOT NULL DEFAULT 'FILE';

ALTER TABLE public.task_artifacts
    ADD COLUMN IF NOT EXISTS source_url TEXT;

UPDATE public.task_artifacts
SET artifact_kind = CASE
    WHEN upper(btrim(coalesce(artifact_kind, ''))) = 'LINK' THEN 'LINK'
    ELSE 'FILE'
END
WHERE artifact_kind IS NULL
   OR btrim(artifact_kind) = ''
   OR artifact_kind <> upper(btrim(artifact_kind))
   OR upper(btrim(artifact_kind)) NOT IN ('FILE', 'LINK');

ALTER TABLE public.task_artifacts
    ALTER COLUMN artifact_kind SET DEFAULT 'FILE',
    ALTER COLUMN artifact_kind SET NOT NULL;

ALTER TABLE public.task_artifacts
    ALTER COLUMN storage_object_id DROP NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'task_artifacts_artifact_kind_check'
          AND conrelid = 'public.task_artifacts'::regclass
    ) THEN
        ALTER TABLE public.task_artifacts
            ADD CONSTRAINT task_artifacts_artifact_kind_check
            CHECK (artifact_kind IN ('FILE', 'LINK'));
    END IF;
END $$;

COMMIT;
