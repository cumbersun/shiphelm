-- Existing folders remain space-owned. Personal grants live only on root folders.
BEGIN;
ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS scope varchar(8) NOT NULL DEFAULT 'space';
ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS owner_id uuid REFERENCES public.users(id);
ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS read_user_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE public.query_view_folders ADD COLUMN IF NOT EXISTS write_user_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE public.query_view_folders ALTER COLUMN business_id DROP NOT NULL;
DROP INDEX IF EXISTS public.uq_query_view_folder_root;
DROP INDEX IF EXISTS public.uq_query_view_folder_name;
CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_root ON public.query_view_folders(space_id,business_id)
    WHERE scope='space' AND business_id IS NOT NULL AND parent_id IS NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_scope_name ON public.query_view_folders
    (space_id, scope, COALESCE(owner_id,'00000000-0000-0000-0000-000000000000'::uuid), COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid), name)
    WHERE deleted_at IS NULL;
COMMIT;
