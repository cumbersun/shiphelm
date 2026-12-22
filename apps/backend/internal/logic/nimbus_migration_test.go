package logic

import (
	"os"
	"strings"
	"testing"
)

func TestNimbusReleaseOrderMigrationContainsContract(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_nimbus_release_orders.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	for _, fragment := range []string{
		"DROP TABLE IF EXISTS public.nimbus_release_orders",
		"CREATE TABLE public.nimbus_release_orders",
		"ticket_no text PRIMARY KEY",
		"object_type varchar(16) NOT NULL",
		"object_id uuid NOT NULL",
		"CHECK (object_type IN ('feat', 'bug'))",
		"CHECK (status IN ('SUBMITTED', 'APPROVED', 'PUBLISHED', 'FAILED', 'CANCELLED'))",
		"CHECK (object_type <> 'feat' OR work_item_id IS NOT NULL)",
		"idx_nimbus_release_orders_reconcile",
		"idx_nimbus_release_orders_object",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("migration missing %q", fragment)
		}
	}
}

func TestNimbusReleaseOrderAssociationMigrationUpdatesEmptyTable(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_nimbus_release_orders_association.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if strings.Contains(sql, "DROP TABLE") {
		t.Fatal("association migration must not drop the existing table")
	}
	for _, fragment := range []string{
		"DROP CONSTRAINT nimbus_release_orders_pkey",
		"ADD COLUMN id uuid PRIMARY KEY DEFAULT gen_random_uuid()",
		"uq_nimbus_release_orders_association",
		"COALESCE(work_item_id, '00000000-0000-0000-0000-000000000000'::uuid)",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("association migration missing %q", fragment)
		}
	}
}

func TestNimbusReleaseOrderInspectionTriggeredMigration(t *testing.T) {
	raw, err := os.ReadFile("../../sql/migrations/add_nimbus_release_orders_inspection_triggered.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(raw)
	if strings.Contains(sql, "DROP TABLE") {
		t.Fatal("inspection trigger migration must not drop the existing table")
	}
	for _, fragment := range []string{
		"ALTER TABLE public.nimbus_release_orders",
		"ADD COLUMN IF NOT EXISTS inspection_triggered_at timestamptz",
	} {
		if !strings.Contains(sql, fragment) {
			t.Fatalf("inspection trigger migration missing %q", fragment)
		}
	}
}
