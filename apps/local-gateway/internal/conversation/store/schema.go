/**
 * @file apps/local-gateway/internal/conversation/store/schema.go
 * @module local-gateway/conversation/store
 * @description 冻结的 Gateway conversation-v1 SQLite schema 与 user_version migration。
 * @owner Snow-Web3-BE
 */
package store

const schemaVersion = 3

const schemaV1 = `
CREATE TABLE meta (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE workspace_bindings (
    workspace_ref TEXT PRIMARY KEY,
    path TEXT NOT NULL,
    real_path TEXT NOT NULL,
    display_name TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX uq_workspace_bindings_real_path ON workspace_bindings(real_path);
CREATE TABLE local_runs (
    run_id TEXT PRIMARY KEY,
    conversation_id TEXT NOT NULL,
    dispatch_version INTEGER NOT NULL,
    dispatch_payload_sha256 BLOB NOT NULL,
    execution_boot_id TEXT NOT NULL,
    provider TEXT NOT NULL,
    provider_session_id_before TEXT,
    provider_session_id_after TEXT,
    workspace_ref TEXT,
    local_state TEXT NOT NULL,
    next_seq INTEGER NOT NULL DEFAULT 1,
    last_acked_seq INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (workspace_ref) REFERENCES workspace_bindings(workspace_ref)
);
CREATE TABLE active_run_ledger (
    run_id TEXT PRIMARY KEY,
    execution_boot_id TEXT NOT NULL,
    pid INTEGER,
    pgid INTEGER,
    process_started_at TEXT,
    executable_identity TEXT,
    workspace_ref TEXT,
    state TEXT NOT NULL CHECK (state IN ('starting', 'running', 'stopping')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (run_id) REFERENCES local_runs(run_id)
);
CREATE TABLE event_outbox (
    run_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    event_type TEXT NOT NULL,
    event_name TEXT NOT NULL,
    execution_boot_id TEXT NOT NULL,
    payload_json BLOB NOT NULL,
    payload_sha256 BLOB NOT NULL,
    emitted_at TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY (run_id, seq),
    FOREIGN KEY (run_id) REFERENCES local_runs(run_id)
);
CREATE INDEX idx_event_outbox_created ON event_outbox(created_at);
CREATE TABLE skill_cache (
    skill_id TEXT NOT NULL,
    version TEXT NOT NULL,
    digest TEXT NOT NULL,
    content BLOB NOT NULL,
    created_at TEXT NOT NULL,
    last_used_at TEXT NOT NULL,
    PRIMARY KEY (skill_id, version, digest)
);`

const schemaV2 = `CREATE TABLE IF NOT EXISTS oversized_result_archive (
 run_id TEXT NOT NULL, seq INTEGER NOT NULL, payload_json BLOB NOT NULL,
 payload_sha256 BLOB NOT NULL, event_name TEXT NOT NULL, execution_boot_id TEXT NOT NULL,
 emitted_at TEXT NOT NULL, PRIMARY KEY(run_id,seq));`

const schemaV3 = `CREATE TABLE selected_document_files (file_ref TEXT PRIMARY KEY, path TEXT NOT NULL);`
