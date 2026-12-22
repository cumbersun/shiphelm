# ShipHelm schema bootstrap

This migration skeleton applies the schema subset in [manifest.txt](manifest.txt) to a new PostgreSQL 16 database. Its scope includes the original tables, requirement templates, user roles, project knowledge, skill schema and activity outbox. The upstream schema also inserts its bundled baseline defaults. The complete release schema, separately reviewed synthetic seed data and legacy upgrades are tracked by later WBS work.

With PostgreSQL client and Python 3 installed, set the standard PostgreSQL connection environment for the target database and run from the repository root in Bash:

```bash
set -o pipefail
python3 scripts/sql/shiphelm/migrate.py | psql -X
```

Keep manifest IDs stable and append future migrations in dependency order. Legacy SQL filenames may repeat a version prefix. The manifest assigns distinct execution IDs. Treat manifest entries as trusted, reviewed SQL. Review each file for compatibility with a single transaction, including transaction control, psql commands and nontransactional operations. The renderer checks common forms and depends on file review for SQL semantics.

The runner takes a session advisory lock before inspecting the ledger. Each migration and its checksum are recorded in the same transaction. Re-running applies only pending migrations. A checksum mismatch or interior gap in the applied history stops the run before new migrations are applied. Keep the ledger with the database during backups and restores. Use a migration role with permissions to create the ledger, temporary tables, extensions and schema objects, and to update objects owned by that role. The baseline enables pgcrypto and pg_trgm.

Run `bash scripts/sql/shiphelm/test-migrate.sh` to check concurrent startup, repeat execution, rollback and history checks on an isolated PostgreSQL 16 container.

## Optional demo data

After the bootstrap passes, seed a disposable demo database explicitly:

```bash
psql -X -v ON_ERROR_STOP=1 -f scripts/sql/shiphelm/demo-seed.sql
```

The fictional Observatory fixture includes an inactive owner with an empty login name, a project, a requirement, a completed release phase and a completed task. Seed reruns retain edits to existing fixture rows. The fixture uses the bootstrap's seeded PM role and inserts no credentials, GitHub identities or live work. The ordinary migration command does not apply the fixture.

This fixture exercises the legacy requirement task relation in the selected schema. The current Web and MCP paths still need the release schema, including spaces, membership, GitHub identities and work-item migrations, before an authenticated demo can run end to end.
