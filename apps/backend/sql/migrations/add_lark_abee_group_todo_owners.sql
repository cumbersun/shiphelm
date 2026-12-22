-- Additive rollout: historical empty sets retain the existing single owner.
-- Deploy this column before code that reads it. Do not rewrite existing intents.
ALTER TABLE lark_abee_group_todos
 ADD COLUMN IF NOT EXISTS assignee_open_ids jsonb NOT NULL DEFAULT '[]'::jsonb
 CHECK (jsonb_typeof(assignee_open_ids) = 'array');

-- Keep the complete all-owner proof even after the live reaction snapshot changes.
CREATE TABLE IF NOT EXISTS lark_abee_group_todo_owner_done_evidence (
 todo_id uuid NOT NULL REFERENCES lark_abee_group_todos(id) ON DELETE CASCADE,
 source_version text NOT NULL,
 snapshot_version varchar(64) NOT NULL,
 owner_ids jsonb NOT NULL CHECK(jsonb_typeof(owner_ids)='array'),
 reactions jsonb NOT NULL CHECK(jsonb_typeof(reactions)='array'),
 recorded_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(todo_id,source_version,snapshot_version)
);
