-- Add and normalize the editable requirement summary column.
-- The product limit is 100 Chinese characters, stored as varchar(300).

ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS summary varchar(300);

ALTER TABLE public.requirements
    ALTER COLUMN summary TYPE varchar(300);

UPDATE public.requirements
SET summary = ''
WHERE summary IS NULL;

ALTER TABLE public.requirements
    ALTER COLUMN summary SET DEFAULT '',
    ALTER COLUMN summary SET NOT NULL;

COMMENT ON COLUMN public.requirements.summary IS
    'Requirement summary, limited to 100 Chinese characters';
