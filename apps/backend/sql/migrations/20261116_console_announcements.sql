-- REQ-12064. Run after 20261112_console.sql. Additive, repeatable; rollback keeps publication/audit data.
CREATE TABLE IF NOT EXISTS console_announcements (
 id uuid PRIMARY KEY, title text NOT NULL DEFAULT '', type text NOT NULL CHECK(type IN ('maintenance','incident','product','release','other')),
 summary text NOT NULL DEFAULT '', body text NOT NULL DEFAULT '', audience_mode text NOT NULL CHECK(audience_mode IN ('all','selected')),
 recipient_ids jsonb NOT NULL DEFAULT '[]', banner_enabled boolean NOT NULL DEFAULT false, banner_text text NOT NULL DEFAULT '', banner_expires_at timestamptz,
 status text NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','published','withdrawn')),
 version bigint NOT NULL DEFAULT 1, source_version bigint NOT NULL DEFAULT 0, content_revision bigint NOT NULL DEFAULT 0,
 recipient_count integer NOT NULL DEFAULT 0, created_by uuid NOT NULL REFERENCES users(id), updated_by uuid NOT NULL REFERENCES users(id),
 created_at timestamptz NOT NULL, updated_at timestamptz NOT NULL, published_at timestamptz, banner_stopped_at timestamptz, withdrawn_at timestamptz, deleted_at timestamptz
);
CREATE INDEX IF NOT EXISTS idx_console_announcements_list ON console_announcements(updated_at DESC,id) WHERE deleted_at IS NULL;
CREATE TABLE IF NOT EXISTS console_announcement_recipients (
 announcement_id uuid NOT NULL REFERENCES console_announcements(id), user_id uuid NOT NULL REFERENCES users(id), published_at timestamptz NOT NULL,
 banner_dismissed_at timestamptz, PRIMARY KEY(announcement_id,user_id)
);
CREATE INDEX IF NOT EXISTS idx_console_announcement_user ON console_announcement_recipients(user_id,published_at DESC,announcement_id);
CREATE TABLE IF NOT EXISTS console_announcement_publish_previews (
 token uuid PRIMARY KEY, actor_id uuid NOT NULL REFERENCES users(id), announcement_id uuid NOT NULL REFERENCES console_announcements(id),
 version bigint NOT NULL, content jsonb NOT NULL, recipient_ids jsonb NOT NULL, recipient_count integer NOT NULL, expires_at timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_console_announcement_preview_expiry ON console_announcement_publish_previews(expires_at);
CREATE TABLE IF NOT EXISTS console_announcement_operations (
 operation_id uuid PRIMARY KEY, actor_id uuid NOT NULL REFERENCES users(id), action text NOT NULL, resource_id text NOT NULL,
 payload_hash text NOT NULL, result jsonb NOT NULL, created_at timestamptz NOT NULL
);
