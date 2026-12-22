-- Apply before deploying backend reads/writes of attachments.file_name.
-- Existing attachments have no recoverable original filename and retain URL fallback.
ALTER TABLE public.attachments
    ADD COLUMN IF NOT EXISTS file_name TEXT NOT NULL DEFAULT '';
COMMENT ON COLUMN public.attachments.file_name IS 'Original uploaded file name for display; empty for legacy attachments';
