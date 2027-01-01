#!/usr/bin/env python3
"""Unit tests for check-schema-reconciliation.py policy & single-source-of-truth rules."""

from __future__ import annotations

from pathlib import Path
import runpy
import unittest

DIRECTORY = Path(__file__).resolve().parent
RECONCILE_SCRIPT = DIRECTORY / "check-schema-reconciliation.py"
TEST_MIGRATE_SCRIPT = DIRECTORY / "test-migrate.sh"

MOD = runpy.run_path(str(RECONCILE_SCRIPT))
RETAINED_ANNOUNCEMENT_TABLES = MOD["RETAINED_ANNOUNCEMENT_TABLES"]
is_excluded = MOD["is_excluded"]
discover_backend_tables = MOD["discover_backend_tables"]
reconcile_tables = MOD["reconcile_tables"]


class SchemaReconciliationPolicyTest(unittest.TestCase):
    def test_four_announcement_tables_are_retained_and_not_excluded(self) -> None:
        expected = {
            "console_announcements",
            "console_announcement_recipients",
            "console_announcement_publish_previews",
            "console_announcement_operations",
        }
        self.assertEqual(set(RETAINED_ANNOUNCEMENT_TABLES), expected)

        for tbl in expected:
            self.assertFalse(is_excluded(tbl), f"{tbl} must not be excluded")
            self.assertFalse(is_excluded(tbl.upper()), f"{tbl.upper()} must not be excluded")

        retained, excluded = discover_backend_tables()
        for tbl in expected:
            self.assertIn(tbl, retained, f"{tbl} must be required in retained tables")
            self.assertNotIn(tbl, excluded, f"{tbl} must not be classified as excluded")

    def test_other_console_tables_remain_excluded(self) -> None:
        forbidden_console_tables = (
            "console_members",
            "console_member_modules",
            "console_audit_logs",
            "console_announcement_extra",
            "console_settings",
        )
        for tbl in forbidden_console_tables:
            self.assertTrue(is_excluded(tbl), f"{tbl} must remain excluded")

    def test_group_a_and_b_exclusions_remain_enforced(self) -> None:
        forbidden_tables = (
            "competitor_monitor_items",
            "cosignal_events",
            "lark_messages",
            "product_acceptance_orders",
            "bug_progress_abee_outbox",
            "task_progress_abee_outbox",
            "requirement_translation_orders",
            "nimbus_release_orders",
            "knowledge_source_mappings",
        )
        for tbl in forbidden_tables:
            self.assertTrue(is_excluded(tbl), f"{tbl} must remain excluded")

    def test_reconcile_tables_accepts_valid_schema_with_announcements(self) -> None:
        retained = {"users", "spaces"} | set(RETAINED_ANNOUNCEMENT_TABLES)
        actual = set(retained) | {"shiphelm_schema_migrations"}
        missing, forbidden = reconcile_tables(retained, actual)
        self.assertEqual(missing, [])
        self.assertEqual(forbidden, [])

    def test_reconcile_tables_fails_when_any_announcement_table_is_missing(self) -> None:
        retained = {"users"} | set(RETAINED_ANNOUNCEMENT_TABLES)
        for tbl in sorted(RETAINED_ANNOUNCEMENT_TABLES):
            actual = set(retained) - {tbl}
            missing, forbidden = reconcile_tables(retained, actual)
            self.assertEqual(missing, [tbl])
            self.assertEqual(forbidden, [])

    def test_reconcile_tables_fails_when_other_console_or_excluded_table_exists(self) -> None:
        retained = {"users"} | set(RETAINED_ANNOUNCEMENT_TABLES)
        actual = set(retained) | {
            "console_members",
            "console_audit_logs",
            "lark_messages",
            "nimbus_release_orders",
        }
        missing, forbidden = reconcile_tables(retained, actual)
        self.assertEqual(missing, [])
        self.assertEqual(
            forbidden,
            ["console_audit_logs", "console_members", "lark_messages", "nimbus_release_orders"],
        )

    def test_migrate_script_has_no_duplicate_exclusion_sql_rules(self) -> None:
        text = TEST_MIGRATE_SCRIPT.read_text(encoding="utf-8")
        for duplicated_pattern in (
            "tablename LIKE 'console_%'",
            "tablename LIKE 'competitor_monitor%'",
            "tablename LIKE 'cosignal%'",
            "tablename LIKE 'lark_%'",
            "tablename LIKE 'product_acceptance_%'",
        ):
            self.assertNotIn(
                duplicated_pattern,
                text,
                f"test-migrate.sh must not duplicate exclusion rule: {duplicated_pattern}",
            )


if __name__ == "__main__":
    unittest.main()
