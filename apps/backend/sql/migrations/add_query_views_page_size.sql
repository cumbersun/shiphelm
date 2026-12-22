-- query_views: persist view page size (pageSize), default 20
ALTER TABLE public.query_views
    ADD COLUMN IF NOT EXISTS page_size int NOT NULL DEFAULT 20;
