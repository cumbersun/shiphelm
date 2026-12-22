-- 视图快捷筛选（子筛选）：挂在 query_views 下，权限继承主视图
CREATE TABLE IF NOT EXISTS public.query_view_quick_filters (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    view_id       uuid NOT NULL REFERENCES public.query_views(id),
    name          varchar(128) NOT NULL,
    combine_logic varchar(8) NOT NULL DEFAULT 'AND'
                  CHECK (combine_logic IN ('AND', 'OR')),
    filter        jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_by    uuid NOT NULL REFERENCES public.users(id),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    deleted_at    timestamptz NULL
);

CREATE INDEX IF NOT EXISTS idx_qvq_view_id_active
    ON public.query_view_quick_filters (view_id)
    WHERE deleted_at IS NULL;
