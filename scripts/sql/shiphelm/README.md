# ShipHelm schema bootstrap

This migration runner applies the ordered schema baseline in [manifest.txt](manifest.txt) to PostgreSQL 16.

## Migration structure

- **`001`–`010` (frozen legacy skeleton)**: Original upstream SQL files under `scripts/sql/V*.sql` covering early core tables (`users`, `roles`, `skills`, `documents`, `projects`, `requirements`, templates, user roles, project knowledge, skill grants, and `activity_outbox`). These files are strictly frozen to preserve ledger checksums for existing databases.
- **`011`–`012` (v0.1 core baseline under `migrations/`)**: Clean, idempotent, single-transaction baseline migrations authored directly against Backend Go models and repositories:
  - `011_core_identity_spaces_rbac.sql`: `users`/`roles` incremental columns, `spaces`, `business`, `space_business`, `parent_business_info`, `business_repositories`, `business_modules`, RBAC tables (`permission_groups`, `permission_items`, `permission_group_items`, `user_groups`, `user_group_members`, `role_assignments`, `business_user_group_permissions`), `audit_rules`/`audit_logs`, `projects` extensions, project members/relations/risks, and `tags`.
  - `012_core_workitems_gateway_mcp_webhooks.sql`: `requirements`/template/phase/node extensions, dual-write `requirement_business` & `requirement_business_line`, comments/relations/tags, `work_items`, `requirement_tasks` extensions, `storage_objects`, `task_artifacts`, owner bindings, attachments, Local Gateway & Local Conversation tables (`gateway_configs`, `local_gateway_devices`, `local_conversations`, `local_conversation_messages`, `local_conversation_runs`, `local_conversation_run_events`, `local_conversation_artifacts`), MCP credentials & configs (`agent_api_credentials`, `mcp_server_configs`), and Webhook delivery tables (`webhook_subscriptions`, `webhook_events`, `webhook_deliveries`, `webhook_delivery_attempts`, `webhook_fanout_offsets`).
- **`013`–`014` (v0.1 self-hosted authentication tables)**: Direct manifest references to `apps/backend/sql/migrations/20261224_user_identities.sql` (GitHub OAuth identity mappings) and `apps/backend/sql/migrations/20261224_user_local_credentials.sql` (explicit local password login).
- **`015` (extended retained Backend modules under `migrations/`)**:
  - `015_extended_collaboration_cases_workflows.sql`: Clean, idempotent, single-transaction baseline covering all remaining retained Backend modules: Bugs & progress (`bugs`, `bug_seq`, `bug_work_items`, `bug_documents`, `bug_tags`, `bug_progress_*`), Missions & work-item acceptance reports (`missions`, `mission_no_seq`, `mission_business`, `mission_members`, `mission_acceptance_records`, `acceptance_checklist_templates`, `work_item_acceptance_reports*`, `work_item_environment_acceptances`), Iterations (`iterations`, `iteration_calendars`), Feedback Center (`feedback_*`), Agents/Prompts/Skills extensions & MCP statistics (`agents`, `agent_*`, `prompt_templates`, `skill_favorites`, `skill_usage_events`, `mcp_stat_*`), Workflows & execution runtime (`workflows`, `workflow_*`), Query Views/Navigation/Workbench (`query_views`, `query_view_*`, `user_view_pins`, `navigation_favorites`, `user_workbench_onboarding`, `workbench_message_reads`), Knowledge Bases (`knowledge_bases`, `knowledge_base_permissions`), Requirement Node Members, Multica integration (`user_integration_credentials`, `work_item_multica_bindings`), Task urges/progress, Collaboration assessment, Context Sync outbox, Resource Pool, Vibe Share, and Case Management (29 `cases`/`case_*` tables).
- **`016`–`020` (incremental v0.1 migrations)**:
  - `016_mcp_personal_tokens.sql`, `V030__create_enum_configs_table.sql`, `018_console_announcements.sql` (the 4 retained v0.1 main-site announcement tables: `console_announcements`, `console_announcement_recipients`, `console_announcement_publish_previews`, `console_announcement_operations`), `019_project_status_constraint.sql`, and `020_role_pmo.sql`.
- **`021` (Bug collaboration business lines)**: Adds `bug_business`, with a unique UUID pair, foreign keys that cascade on parent hard deletion, and indexes for lookups in both directions. An equivalent historical table keeps its existing relationships and receives a reverse index if needed. An incompatible table stops the migration without recording version 021.
- **`022` (Query view space associations)**: Appended after `021` in `manifest.txt`. Adds `view_spaces` (`view_id`, `space_id`, `created_at`) matching `query_views(id)` and `spaces(id)` UUID primary keys, with `PRIMARY KEY (view_id, space_id)` deduplication, cascading foreign keys on hard deletion of either parent, and a reverse index on `space_id`. Upgrading from `020` applies `021` and `022` in order; an equivalent historical `view_spaces` table keeps its valid rows and receives a reverse index if missing, while an incompatible schema aborts without recording version 022.
- **`023` (Default product template `start_1` anchor)**: Adds the pre-completed `start_1` node (`新建`, role `PD`, `can_skip = false`, `skip_task_generation = true`, `sort_order = 1`, `status_text = '新建'`) to the built-in `V004` default product template (`prd-rnd` v1 `START` phase) and shifts `P1`/`P2`/`P3` to `sort_order` 2/3/4 so Backend requirement creation can uniquely mount `REQUIREMENT_INFO_REVIEW` on `start_1` (`apps/backend/internal/review/constants.go`, `apps/backend/internal/logic/requirement_review_integration.go`). Strictly scoped to the built-in `prd-rnd` v1 seed; pre-existing `start_1` nodes, user-customized templates (including custom default templates), `quick-demand`, and already-instantiated requirements remain untouched.
- **Exclusions & reconciliation single source of truth**: `check-schema-reconciliation.py` is the single source of truth for retained v0.1 tables and excluded modules. Removed Group-A enterprise tables (`competitor_monitor_*`, `cosignal_*`), optional `apps/console` tables (`console_*`, **excluding** the 4 retained v0.1 main-site announcement tables listed above), and disabled-by-default Group-B enterprise tables (`lark_*`, `*_abee_*`, `product_acceptance_*`, `requirement_translation_orders`, `nimbus_release_orders`, `knowledge_source_mappings`) are explicitly excluded and enforced by automated schema reconciliation.
- **Reconciliation scope**: `check-schema-reconciliation.py` validates tables statically discovered from non-test Go code under `apps/backend/internal/` (GORM `TableName()`, goctl `table:`, GORM `.Table()`, and raw SQL referencing known repo SQL tables) plus the 4 mandatory v0.1 announcement tables against `information_schema.tables`. Runtime-only tables outside that static discovery scope are tracked in their respective issues rather than inferred by this script.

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

Run the default product template `start_1` regression from the repository root with Docker and Python 3 available:

```bash
bash scripts/sql/shiphelm/test-default-product-template-start-node.sh
```

The script uses a disposable PG16 container and covers empty databases, upgrades from `020` and `022`, idempotent re-runs, `P1`/`P2`/`P3` preservation, pre-existing `start_1` preservation, user custom default templates, and existing instantiated requirements.

Run the Bug collaboration table regression from the repository root with Docker and Python 3 available.

```bash
bash scripts/sql/shiphelm/test-bug-business.sh
```

The script uses a disposable PG16 container and covers empty databases, upgrades from 020, repeated runs, existing relationships, foreign keys, uniqueness, hard deletes, and incompatible schema rejection.

Run the Query View space association regression from the repository root with Docker and Python 3 available:

```bash
bash scripts/sql/shiphelm/test-view-spaces.sh
```

The script uses a disposable PG16 container and covers empty databases, upgrades from `020` and `021`, repeated runs, preservation of existing valid rows, space-scoped read/write isolation, `(view_id, space_id)` uniqueness, cascading foreign keys, and incompatible schema rejection.

Run the isolated PostgreSQL 16 verification suite:

```bash
bash scripts/sql/shiphelm/test-migrate.sh
```

The test suite verifies empty PG16 full migration, concurrent startup locking, idempotent re-runs, incremental `001`–`010` → latest, `001`–`012` → latest, and `001`–`017` (pre-018) → latest upgrades, transactional rollback on failure, ledger gap & checksum tamper blocking, positive & negative Backend Go schema reconciliation (including missing announcement table and forbidden `console_*` / Group-A/B table rejection), and optional demo seed idempotency.

Run the fast policy unit tests (no Docker required):

```bash
python3 -m unittest scripts/sql/shiphelm/test_check_schema_reconciliation.py
```

You can also run the standalone schema reconciliation script directly (spins up an isolated `postgres:16-alpine` container, applies `migrate.py`, and reconciles every retained Backend table declared in `apps/backend/internal/` against `information_schema.tables`):

```bash
python3 scripts/sql/shiphelm/check-schema-reconciliation.py
```

To reconcile against an already-migrated PostgreSQL instance using standard `PG*` environment variables, pass `--use-pg-env`.

## Optional demo data

After migrations pass, seed a disposable demo database explicitly (ordinary migrations never run this file):

```bash
psql -X -v ON_ERROR_STOP=1 -f scripts/sql/shiphelm/demo-seed.sql
```

The synthetic Observatory fixture inserts an inactive demo user (with an empty login name and zero credentials or GitHub identities), a default space, a business line, a project, a requirement (with `requirement_business` and `requirement_business_line`), a completed release phase/node, a completed work item, and a completed task. Re-running the seed preserves manual edits to existing fixture rows.
