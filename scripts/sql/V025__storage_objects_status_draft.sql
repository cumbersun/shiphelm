-- Activity pre-upload writes status=DRAFT (two-phase: draft → ACTIVE).
-- Existing local/prod storage_objects_status_check only allows
-- PENDING/ACTIVE/ORPHAN/CORRUPTED/DELETED, so INSERT 500s with SQLSTATE 23514.
-- Union both vocabularies. Idempotent replace.

ALTER TABLE public.storage_objects
    DROP CONSTRAINT IF EXISTS storage_objects_status_check;

ALTER TABLE public.storage_objects
    ADD CONSTRAINT storage_objects_status_check
    CHECK (
        status IN (
            'PENDING',
            'ACTIVE',
            'ORPHAN',
            'CORRUPTED',
            'DELETED',
            'deleted',
            'DRAFT',
            'draft'
        )
    );
