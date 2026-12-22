//go:build integration

package handler

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestWorkflowMigrationAndCRUDOnPostgres(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("WORKFLOW_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("WORKFLOW_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	schema := "workflow_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	quotedSchema := `"` + schema + `"`
	if err := db.Exec("CREATE SCHEMA " + quotedSchema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Exec("DROP SCHEMA " + quotedSchema + " CASCADE").Error
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})

	setup := `
CREATE TABLE SCHEMA.users (id UUID PRIMARY KEY);
CREATE TABLE SCHEMA.business (id UUID PRIMARY KEY);
CREATE TABLE SCHEMA.requirement_templates (id UUID PRIMARY KEY);
CREATE TABLE SCHEMA.requirement_template_nodes (id UUID PRIMARY KEY);
`
	if err := db.Exec(strings.ReplaceAll(setup, "SCHEMA", quotedSchema)).Error; err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../sql/migrations/add_workflows.sql")
	if err != nil {
		t.Fatal(err)
	}
	migration := strings.ReplaceAll(string(raw), "public.", quotedSchema+".")
	if err := db.Exec(migration).Error; err != nil {
		t.Fatalf("first migration: %v", err)
	}
	if err := db.Exec(migration).Error; err != nil {
		t.Fatalf("migration must be rerunnable: %v", err)
	}

	userID := uuid.NewString()
	templateID := uuid.NewString()
	nodeID := uuid.NewString()
	workflowOne := uuid.NewString()
	workflowTwo := uuid.NewString()
	workflowLegacy := uuid.NewString()
	businessID := uuid.NewString()
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO ` + quotedSchema + `.users (id) VALUES (?)`, []any{userID}},
		{`INSERT INTO ` + quotedSchema + `.business (id) VALUES (?)`, []any{businessID}},
		{`INSERT INTO ` + quotedSchema + `.requirement_templates (id) VALUES (?)`, []any{templateID}},
		{`INSERT INTO ` + quotedSchema + `.requirement_template_nodes (id) VALUES (?)`, []any{nodeID}},
		{`INSERT INTO ` + quotedSchema + `.workflows (id, name, scene, owner_user_id, graph) VALUES (?, 'one', 'test', ?, '{"nodes":[],"edges":[]}'::jsonb)`, []any{workflowOne, userID}},
		{`INSERT INTO ` + quotedSchema + `.workflows (id, name, scene, owner_user_id, graph) VALUES (?, 'two', 'test', ?, '{"nodes":[],"edges":[]}'::jsonb)`, []any{workflowTwo, userID}},
		{`INSERT INTO ` + quotedSchema + `.workflows (id, name, scope_type, scope_business_id, scene, owner_user_id) VALUES (?, 'legacy', 'BUSINESS_LINE', ?, 'test', ?)`, []any{workflowLegacy, businessID, userID}},
		{`INSERT INTO ` + quotedSchema + `.workflow_node_bindings (workflow_id, template_id, template_name, node_id, node_name, is_default) VALUES (?, ?, 'template', ?, 'node', true)`, []any{workflowOne, templateID, nodeID}},
	} {
		if err := db.Exec(statement.query, statement.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	scopeMigrationRaw, err := os.ReadFile("../../sql/migrations/simplify_workflow_scope_levels.sql")
	if err != nil {
		t.Fatal(err)
	}
	scopeMigration := strings.ReplaceAll(string(scopeMigrationRaw), "public.", quotedSchema+".")
	for range 2 {
		if err := db.Exec(scopeMigration).Error; err != nil {
			t.Fatalf("workflow scope migration must be rerunnable: %v", err)
		}
	}
	var migratedScope string
	var migratedBusinessID *string
	if err := db.Raw(`SELECT scope_type, scope_business_id FROM `+quotedSchema+`.workflows WHERE id = ?`, workflowLegacy).Row().Scan(&migratedScope, &migratedBusinessID); err != nil || migratedScope != workflowScopeOrganization || migratedBusinessID != nil {
		t.Fatalf("legacy workflow scope=%q businessID=%v err=%v", migratedScope, migratedBusinessID, err)
	}
	if err := db.Exec(`UPDATE `+quotedSchema+`.workflows SET scope_type = 'BUSINESS_LINE' WHERE id = ?`, workflowLegacy).Error; err == nil {
		t.Fatal("business-line workflow scope must be rejected after migration")
	}

	var graphText string
	if err := db.Raw(`SELECT graph::text FROM `+quotedSchema+`.workflows WHERE id = ?`, workflowOne).Scan(&graphText).Error; err != nil || !strings.Contains(graphText, "nodes") {
		t.Fatalf("workflow CRUD graph=%q err=%v", graphText, err)
	}
	updatedGraph := `{"nodes":[{"id":"agent-1"}],"edges":[]}`
	if err := db.Exec(`UPDATE `+quotedSchema+`.workflows SET name = 'updated', graph = ?::jsonb WHERE id = ?`, updatedGraph, workflowOne).Error; err != nil {
		t.Fatalf("update workflow: %v", err)
	}
	var updatedName string
	if err := db.Raw(`SELECT name, graph::text FROM `+quotedSchema+`.workflows WHERE id = ?`, workflowOne).Row().Scan(&updatedName, &graphText); err != nil || updatedName != "updated" || !strings.Contains(graphText, "agent-1") {
		t.Fatalf("updated workflow name=%q graph=%q err=%v", updatedName, graphText, err)
	}
	duplicate := db.Exec(`INSERT INTO `+quotedSchema+`.workflow_node_bindings (workflow_id, template_id, template_name, node_id, node_name, is_default) VALUES (?, ?, 'template', ?, 'node', true)`, workflowTwo, templateID, nodeID).Error
	if duplicate == nil || !isWorkflowDefaultConstraintError(duplicate) {
		t.Fatalf("second default binding must fail with named unique constraint: %v", duplicate)
	}
	if err := db.Exec(`INSERT INTO `+quotedSchema+`.workflow_publications (workflow_id, version, graph, created_by) VALUES (?, 1, ?::jsonb, ?)`, workflowOne, updatedGraph, userID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE `+quotedSchema+`.workflows SET status = 'PUBLISHED' WHERE id = ?`, workflowOne).Error; err != nil {
		t.Fatal(err)
	}
	updateSQL := strings.ReplaceAll(workflowUpdateSQL, "public.", quotedSchema+".") + " AND scope_type = 'PERSONAL' RETURNING *"
	for _, test := range []struct{ graph, status string }{
		{`{ "edges": [], "nodes": [{"id": "agent-1"}] }`, "PUBLISHED"},
		{`{"nodes":[{"id":"agent-2"}],"edges":[]}`, "DRAFT"},
		{`{"nodes":[{"id":"agent-2"}],"edges":[]}`, "DRAFT"},
	} {
		var saved workflowRow
		if err := db.Raw(updateSQL, "新名称", "新说明", "PERSONAL", "质量测试", test.graph, time.Now(), test.graph, workflowOne, userID).Scan(&saved).Error; err != nil {
			t.Fatal(err)
		}
		if saved.Status != test.status || saved.Name != "新名称" || saved.Description != "新说明" {
			t.Fatalf("unexpected saved workflow: %+v", saved)
		}
		var unchanged bool
		if err := db.Raw(`SELECT graph = ?::jsonb FROM `+quotedSchema+`.workflow_publications WHERE workflow_id = ? AND version = 1`, updatedGraph, workflowOne).Scan(&unchanged).Error; err != nil || !unchanged {
			t.Fatalf("published graph changed: %v", err)
		}
		var count int64
		if err := db.Raw(`SELECT COUNT(*) FROM `+quotedSchema+`.workflow_node_bindings WHERE workflow_id = ? AND is_default = true`, workflowOne).Scan(&count).Error; err != nil || count != 1 {
			t.Fatalf("published binding changed: count=%d err=%v", count, err)
		}
	}
	if err := db.Exec(`DELETE FROM `+quotedSchema+`.workflows WHERE id = ?`, workflowOne).Error; err != nil {
		t.Fatalf("delete workflow: %v", err)
	}
	var bindingCount int64
	if err := db.Raw(`SELECT COUNT(*) FROM `+quotedSchema+`.workflow_node_bindings WHERE workflow_id = ?`, workflowOne).Scan(&bindingCount).Error; err != nil || bindingCount != 0 {
		t.Fatalf("workflow binding cascade count=%d err=%v", bindingCount, err)
	}
}
