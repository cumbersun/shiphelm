CREATE TABLE IF NOT EXISTS public.query_view_legacy_backup_20261030 (
 batch_id uuid NOT NULL, object_kind varchar(8) NOT NULL, object_id uuid NOT NULL,
 before_json jsonb NOT NULL, after_json jsonb NOT NULL,
 PRIMARY KEY(batch_id,object_kind,object_id)
);
