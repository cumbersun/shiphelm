BEGIN;

CREATE TABLE IF NOT EXISTS public.bug_documents (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    bug_id uuid NOT NULL REFERENCES public.bugs (id),
    kind varchar(16) NOT NULL,
    title varchar(512) NOT NULL DEFAULT '',
    source_url text,
    object_key text,
    format varchar(32) NOT NULL DEFAULT '',
    mime_type varchar(128) NOT NULL DEFAULT '',
    file_name varchar(512) NOT NULL DEFAULT '',
    size_bytes bigint NOT NULL DEFAULT 0,
    created_by uuid,
    updated_by uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CONSTRAINT bug_documents_kind_check CHECK (kind IN ('FILE', 'LINK'))
);

CREATE INDEX IF NOT EXISTS idx_bug_documents_bug_active
    ON public.bug_documents (bug_id, created_at DESC)
    WHERE deleted_at IS NULL;

COMMIT;
