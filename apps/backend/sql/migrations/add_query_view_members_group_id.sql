-- Migration: Add group_id support to query_view_members
-- Date: 2026-07-23
-- Purpose: Support group-level view permissions alongside user-level permissions

-- 1. Add group_id column (nullable for backward compatibility)
ALTER TABLE public.query_view_members
    ADD COLUMN IF NOT EXISTS group_id UUID;

-- 2. Drop NOT NULL on user_id so group-only rows (user_id=NULL, group_id set) are valid
ALTER TABLE public.query_view_members
    ALTER COLUMN user_id DROP NOT NULL;

-- 3. Add CHECK: exactly one of user_id / group_id must be set
ALTER TABLE public.query_view_members
    ADD CONSTRAINT chk_qvm_one_not_null
    CHECK (
        (user_id IS NOT NULL AND group_id IS NULL)
        OR (user_id IS NULL AND group_id IS NOT NULL)
    );

-- 4. Update unique index to cover both user_id and group_id
DROP INDEX IF EXISTS uk_qvm_view_user_active;
CREATE UNIQUE INDEX uk_qvm_view_user_active
    ON public.query_view_members(view_id, user_id)
    WHERE user_id IS NOT NULL AND deleted_at IS NULL;

CREATE UNIQUE INDEX uk_qvm_view_group_active
    ON public.query_view_members(view_id, group_id)
    WHERE group_id IS NOT NULL AND deleted_at IS NULL;

-- 5. Add index for group_id lookups
CREATE INDEX IF NOT EXISTS idx_qvm_group_active
    ON public.query_view_members(group_id)
    WHERE group_id IS NOT NULL AND deleted_at IS NULL;
