-- Test-only archived DDL for the retired Agent Workflow implementation.
-- Source commit: 8448ca3af44c7cfb1a434171ebf7a6cc3b25b51a
-- Never execute this fixture as an application migration.

-- Historical source: apps/backend/sql/migrations/add_agent_workflow.sql
-- Codrive Agent Workflow: templates are versioned and immutable after publish;
-- the platform database is the only workflow state machine.

create table if not exists workflow_definitions (
    id uuid primary key,
    name varchar(120) not null,
    description text not null default '',
    scope_type varchar(24) not null check (scope_type in ('personal', 'business', 'space')),
    scope_id uuid,
    owner_id uuid not null,
    draft_graph jsonb not null,
    status varchar(24) not null check (status in ('draft', 'published', 'archived')),
    current_version_id uuid,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now(),
    deleted_at timestamptz
);

create table if not exists workflow_versions (
    id uuid primary key,
    workflow_id uuid not null references workflow_definitions(id),
    version varchar(32) not null,
    graph jsonb not null,
    checksum varchar(64) not null,
    published_by uuid not null,
    published_at timestamptz not null default now(),
    status varchar(24) not null check (status in ('active', 'disabled')),
    unique (workflow_id, version)
);

do $$
begin
    if not exists (
        select 1
        from pg_constraint
        where conname = 'workflow_definitions_current_version_fk'
    ) then
        alter table workflow_definitions
            add constraint workflow_definitions_current_version_fk
            foreign key (current_version_id) references workflow_versions(id);
    end if;
end $$;

create table if not exists workflow_bindings (
    id uuid primary key,
    workflow_id uuid not null references workflow_definitions(id),
    workflow_version_id uuid not null references workflow_versions(id),
    scope_type varchar(24) not null check (scope_type in ('personal', 'business', 'space')),
    scope_id uuid,
    work_item_type varchar(80),
    process_node_id uuid,
    task_type varchar(80),
	is_default boolean not null default false,
	priority integer not null default 0,
    created_by uuid not null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

create table if not exists workflow_runs (
    id uuid primary key,
    work_item_id uuid not null,
    task_id uuid,
    workflow_id uuid not null references workflow_definitions(id),
    version_id uuid not null references workflow_versions(id),
    name varchar(120) not null,
    status varchar(40) not null,
    executor_id uuid not null,
    provider varchar(24),
    default_model varchar(120) not null default 'auto',
    workspace_fingerprint varchar(128),
    gateway_device_id varchar(128),
    lock_version bigint not null default 0,
    started_at timestamptz,
    completed_at timestamptz,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

create table if not exists workflow_node_runs (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    node_key varchar(80) not null,
    node_type varchar(24) not null check (node_type in ('agent', 'manual_check', 'condition')),
    status varchar(40) not null,
    activated boolean not null default false,
    current_attempt integer not null default 0,
    started_at timestamptz,
    completed_at timestamptz,
    unique (run_id, node_key)
);

-- Records the exact path selected for each run. Node status alone is not
-- sufficient to reconstruct condition branches and joins after a restart.
create table if not exists workflow_active_edges (
    run_id uuid not null references workflow_runs(id),
    from_node_key varchar(80) not null,
    to_node_key varchar(80) not null,
    activated_at timestamptz not null default now(),
    primary key (run_id, from_node_key, to_node_key)
);

create table if not exists workflow_attempts (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    node_run_id uuid not null references workflow_node_runs(id),
    attempt_no integer not null,
    executor_id uuid not null,
    provider varchar(24) not null,
    native_session_id varchar(160),
    result_token_hash varchar(128) not null,
    context_snapshot jsonb not null default '{}'::jsonb,
    status varchar(40) not null,
    started_at timestamptz,
    submitted_at timestamptz,
    invalidated_at timestamptz,
    unique (node_run_id, attempt_no)
);

create table if not exists workflow_bind_tokens (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    executor_id uuid not null,
    token_hash varchar(128) not null unique,
    expires_at timestamptz not null,
    used_at timestamptz,
    created_at timestamptz not null default now()
);

create table if not exists workflow_results (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    node_run_id uuid not null references workflow_node_runs(id),
    attempt_id uuid references workflow_attempts(id),
    result_text text not null default '',
    result_variables jsonb not null default '{}'::jsonb,
    submitted_by uuid not null,
    submitted_at timestamptz not null default now(),
    idempotency_key varchar(120) not null,
    unique (run_id, idempotency_key)
);

create table if not exists workflow_result_artifacts (
    result_id uuid not null references workflow_results(id),
    artifact_id uuid not null,
    primary key (result_id, artifact_id)
);

create table if not exists workflow_checks (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    node_run_id uuid not null references workflow_node_runs(id),
    checker_id uuid not null,
    decision varchar(24),
    comment text not null default '',
    decided_at timestamptz,
    created_at timestamptz not null default now()
);

create unique index if not exists idx_workflow_checks_node on workflow_checks(node_run_id);

create table if not exists workflow_run_events (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    event_type varchar(80) not null,
    node_run_id uuid references workflow_node_runs(id),
    actor_id uuid,
    payload jsonb not null default '{}'::jsonb,
    created_at timestamptz not null default now()
);

create table if not exists workflow_gateway_leases (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    executor_id uuid not null,
    device_id varchar(128) not null,
    workspace_fingerprint varchar(128) not null,
    lease_token_hash varchar(128) not null,
    expires_at timestamptz not null,
    revoked_at timestamptz,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

create index if not exists idx_workflow_runs_task_status on workflow_runs(task_id, status, updated_at desc);
create index if not exists idx_workflow_runs_work_item_status on workflow_runs(work_item_id, status, updated_at desc);
create index if not exists idx_workflow_runs_executor_status on workflow_runs(executor_id, status);
create index if not exists idx_workflow_node_runs_ready on workflow_node_runs(run_id, status, activated);
create index if not exists idx_workflow_active_edges_run on workflow_active_edges(run_id);
create index if not exists idx_workflow_attempts_run_status on workflow_attempts(run_id, node_run_id, status);
create index if not exists idx_workflow_run_events_run_created on workflow_run_events(run_id, created_at);
create index if not exists idx_workflow_gateway_leases_device_expiry on workflow_gateway_leases(device_id, expires_at);
create index if not exists idx_workflow_bind_tokens_run_expiry on workflow_bind_tokens(run_id, expires_at);
create index if not exists idx_workflow_bindings_match on workflow_bindings(scope_type, scope_id, work_item_type, process_node_id, task_type);

-- Historical source: apps/backend/sql/migrations/add_workflow_agent_conversations.sql
-- Workflow Agent background conversations.
-- One node execution attempt may produce a draft result that must be confirmed
-- in Codrive before the workflow state machine advances. Follow-up turns create
-- another attempt while preserving the native local Agent session.

alter table workflow_attempts
    add column if not exists draft_result_text text not null default '',
    add column if not exists draft_variables jsonb not null default '{}'::jsonb,
    add column if not exists draft_artifact_ids jsonb not null default '[]'::jsonb,
    add column if not exists completed_at timestamptz,
    add column if not exists last_error text not null default '',
    add column if not exists updated_at timestamptz not null default now();

create table if not exists workflow_agent_messages (
    id uuid primary key,
    run_id uuid not null references workflow_runs(id),
    node_run_id uuid not null references workflow_node_runs(id),
    attempt_id uuid references workflow_attempts(id),
    role varchar(24) not null check (role in ('user', 'assistant', 'system')),
    kind varchar(32) not null check (kind in ('instruction', 'message', 'status', 'result', 'error')),
    content text not null default '',
    metadata jsonb not null default '{}'::jsonb,
    created_at timestamptz not null default now()
);

create index if not exists idx_workflow_agent_messages_node_created
    on workflow_agent_messages(run_id, node_run_id, created_at, id);

create index if not exists idx_workflow_attempts_node_updated
    on workflow_attempts(run_id, node_run_id, updated_at desc);
