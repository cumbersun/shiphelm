# ShipHelm schema bootstrap

This migration runner applies the ordered schema baseline in [manifest.txt](manifest.txt) to PostgreSQL 16.

## Migration structure

- **`001`–`010` (frozen legacy skeleton)**: Original upstream SQL files under `scripts/sql/V*.sql` covering early core tables (`users`, `roles`, `skills`, `documents`, `projects`, `requirements`, templates, user roles, project knowledge, skill grants, and `activity_outbox`). These files are strictly frozen to preserve ledger checksums for existing databases.
- **`011`–`012` (v0.1 core baseline under `migrations/`)**: Clean, idempotent, single-transaction baseline migrations authored directly against Backend Go models and repositories:
  - `011_core_identity_spaces_rbac.sql`: `users`/`roles` incremental columns, `spaces`, `business`, `space_business`, `parent_business_info`, `business_repositories`, `business_modules`, RBAC tables (`permission_groups`, `permission_items`, `permission_group_items`, `user_groups`, `user_group_members`, `role_assignments`, `business_user_group_permissions`), `audit_rules`/`audit_logs`, `projects` extensions, project members/relations/risks, and `tags`.
  - `012_core_workitems_gateway_mcp_webhooks.sql`: `requirements`/template/phase/node extensions, dual-write `requirement_business` & `requirement_business_line`, comments/relations/tags, `work_items`, `requirement_tasks` extensions, `storage_objects`, `task_artifacts`, owner bindings, attachments, Local Gateway & Local Conversation tables (`gateway_configs`, `local_gateway_devices`, `local_conversations`, `local_conversation_messages`, `local_conversation_runs`, `local_conversation_run_events`, `local_conversation_artifacts`), MCP credentials & configs (`agent_api_credentials`, `mcp_server_configs`), and Webhook delivery tables (`webhook_subscriptions`, `webhook_events`, `webhook_deliveries`, `webhook_delivery_attempts`, `webhook_fanout_offsets`).
- **`013`–`014` (v0.1 self-hosted authentication tables)**: Direct manifest references to `apps/backend/sql/migrations/20261224_user_identities.sql` (GitHub OAuth identity mappings) and `apps/backend/sql/migrations/20261224_user_local_credentials.sql` (explicit local password login).
- **Exclusions & follow-up**: Removed Group-A enterprise tables (`competitor_monitor_*`, `cosignal_*`) and optional `console_*` tables are excluded. Remaining secondary Backend modules (bugs, missions, iterations, feedback, workflow runtime, query views, case management) are tracked separately by `S1-6b`.

## Running migrations and upgrades

With PostgreSQL client (`psql`) and Python 3 installed, set the standard PostgreSQL connection environment variables (`PGHOST`, `PGPORT`, `PGUSER`, `PGPASSWORD`, `PGDATABASE`) and run from the repository root in Bash:

```bash
set -o pipefail
python3 scripts/sql/shiphelm/migrate.py | psql -X
```

- **Fresh database**: Applies `001` through the latest entry in `manifest.txt` in sequence.
- **Upgrading an existing database (e.g. `001`–`010`)**: Re-running the same command verifies all previously recorded checksums and applies only pending entries (`011`+).

Keep manifest IDs stable and append future migrations in dependency order. Legacy SQL filenames may repeat a version prefix; the manifest assigns distinct sequential IDs. Treat manifest entries as trusted, reviewed SQL and keep every new migration single-transaction compatible (no top-level `BEGIN`/`COMMIT`, no `CONCURRENTLY`, no `OWNER TO` internal roles, no standalone `END;` line inside PL/pgSQL blocks, and end with `;`).

The runner acquires a session advisory lock before inspecting `public.shiphelm_schema_migrations`. Each migration and its SHA-256 checksum are recorded in the same transaction. Any checksum mismatch or interior gap in the ledger stops execution before applying pending migrations. Keep the ledger table in backups and restores. Use a migration role permitted to create the ledger, temporary tables, extensions (`pgcrypto`, `pg_trgm`), sequences, functions, and schema objects.

## Verification

Run the isolated PostgreSQL 16 verification suite:

```bash
bash scripts/sql/shiphelm/test-migrate.sh
```

The test suite verifies empty PG16 full migration, concurrent startup locking, idempotent re-runs, incremental `001`–`010` → latest upgrades, transactional rollback on failure, ledger gap & checksum tamper blocking, core table existence & exclusion checks, and optional demo seed idempotency.

## Optional demo data

After migrations pass, seed a disposable demo database explicitly (ordinary migrations never run this file):

```bash
psql -X -v ON_ERROR_STOP=1 -f scripts/sql/shiphelm/demo-seed.sql
```

The synthetic Observatory fixture inserts an inactive demo user (with an empty login name and zero credentials or GitHub identities), a default space, a business line, a project, a requirement (with `requirement_business` and `requirement_business_line`), a completed release phase/node, a completed work item, and a completed task. Re-running the seed preserves manual edits to existing fixture rows.
