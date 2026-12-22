-- Internal console is deliberately independent of product roles and audit logs.
CREATE TABLE IF NOT EXISTS console_members (
    user_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('admin','member')),
    status text NOT NULL CHECK (status IN ('active','disabled')),
    version bigint NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now(),
    created_by uuid, updated_by uuid
);
CREATE INDEX IF NOT EXISTS console_members_role_status ON console_members(role,status);
CREATE INDEX IF NOT EXISTS console_members_updated ON console_members(updated_at,user_id);
CREATE TABLE IF NOT EXISTS console_member_modules (
    user_id uuid NOT NULL REFERENCES console_members(user_id) ON DELETE CASCADE,
    module_key text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(), created_by uuid,
    PRIMARY KEY(user_id,module_key)
);
CREATE TABLE IF NOT EXISTS console_audit_logs (
    id uuid PRIMARY KEY, operation_id uuid NOT NULL UNIQUE,
    module_key text NOT NULL, action text NOT NULL,
    resource_type text NOT NULL, resource_id text NOT NULL,
    actor_id uuid, actor_label text NOT NULL, target_label text NOT NULL,
    source text NOT NULL CHECK (source IN ('web','bootstrap','recovery')),
    before_state jsonb, after_state jsonb NOT NULL,
    schema_version integer NOT NULL DEFAULT 1,
    request_id text NOT NULL DEFAULT '', summary text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS console_audit_created ON console_audit_logs(created_at,id);
CREATE INDEX IF NOT EXISTS console_audit_resource ON console_audit_logs(resource_type,resource_id,created_at);
CREATE INDEX IF NOT EXISTS console_audit_actor ON console_audit_logs(actor_id,created_at);
