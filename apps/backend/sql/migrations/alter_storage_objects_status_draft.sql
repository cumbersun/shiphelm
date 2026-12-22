-- Keep in sync with scripts/sql/V025__storage_objects_status_draft.sql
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
