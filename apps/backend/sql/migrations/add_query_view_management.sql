-- View organization is separate from the real business hierarchy and work-item data.
CREATE TABLE IF NOT EXISTS public.query_view_folders (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id uuid NOT NULL REFERENCES public.spaces(id),
    business_id uuid NOT NULL REFERENCES public.business(id),
    parent_id uuid NULL REFERENCES public.query_view_folders(id),
    name varchar(20) NOT NULL CHECK (length(trim(name)) > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_root
    ON public.query_view_folders(space_id,business_id) WHERE parent_id IS NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_query_view_folder_name
    ON public.query_view_folders(space_id,COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid),name)
    WHERE deleted_at IS NULL;
CREATE TABLE IF NOT EXISTS public.query_view_settings (
    view_id uuid PRIMARY KEY REFERENCES public.query_views(id),
    folder_id uuid NULL REFERENCES public.query_view_folders(id),
    settings jsonb NOT NULL DEFAULT '{}'::jsonb,
    revision bigint NOT NULL DEFAULT 1
);
CREATE INDEX IF NOT EXISTS idx_query_view_settings_folder ON public.query_view_settings(folder_id);
CREATE TABLE IF NOT EXISTS public.query_view_favorites (
    user_id uuid NOT NULL REFERENCES public.users(id),
    kind varchar(8) NOT NULL CHECK (kind IN ('view','folder')),
    target_id uuid NOT NULL,
    PRIMARY KEY (user_id,kind,target_id)
);
