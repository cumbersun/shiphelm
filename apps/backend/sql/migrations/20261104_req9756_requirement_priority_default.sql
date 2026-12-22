-- REQ-9756: omitted priority defaults to P2. Preserve explicit values and all historical rows.
-- Run before enabling the new creation contract; metadata-only, no data backfill.
SET lock_timeout = '5s';
ALTER TABLE public.requirements ALTER COLUMN priority SET DEFAULT 'P2';
RESET lock_timeout;
