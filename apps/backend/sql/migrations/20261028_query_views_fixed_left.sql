-- null = legacy default pins; [] = explicitly no fixed columns.
ALTER TABLE public.query_views
    ADD COLUMN IF NOT EXISTS fixed_left jsonb NOT NULL DEFAULT 'null'::jsonb;
