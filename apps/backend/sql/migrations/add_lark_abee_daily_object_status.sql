-- REQ-6493: independent, send-time Codrive REQ/WI facts. Only SENT is a baseline.
ALTER TABLE lark_abee_daily_summary_jobs ADD COLUMN IF NOT EXISTS object_status_snapshot jsonb NOT NULL DEFAULT '[]'::jsonb;
