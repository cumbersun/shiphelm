package productacceptance

import (
	"encoding/json"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
)

// Minimal platform prerequisites, shared by current nine-table integration
// tests. Review tables themselves always come from the production schema SQL.
func reviewRuntimeBaseSQL(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/minimal_platform.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func reviewTableDDL(t *testing.T, table string) string {
	t.Helper()
	sql := compactSQL(t, "../../sql/releases/REQ-5263-preproduction/01_schema.sql")
	start := strings.Index(sql, "CREATE TABLE IF NOT EXISTS public."+table+" (")
	if start < 0 {
		t.Fatal("review table missing from production schema", table)
	}
	end := strings.Index(sql[start:], "\n);")
	if end < 0 {
		t.Fatal("review table definition has no terminator", table)
	}
	return sql[start : start+end+4]
}

// Older integration scenarios used an implicit all-space scan. Current code
// requires an explicit scope; keep their source population explicit in fixtures.
func withFixtureSpaces(t *testing.T, db *gorm.DB, config json.RawMessage) json.RawMessage {
	t.Helper()
	var spaces []string
	if err := db.Table("projects").Distinct("space_id").Pluck("space_id", &spaces).Error; err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(config, &fields); err != nil {
		t.Fatal(err)
	}
	fields["SpaceIDs"] = spaces
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
