package repo

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	storex "github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestTemplateSavePreservesIdentityAndIgnoresLegacyBindingPostgres(t *testing.T) {
	dsn := os.Getenv("WORKFLOW_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL")
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "template_binding_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err = admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	defer admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
	db, err := sql.Open("postgres", dsn+" dbname="+name)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) { t.Helper(); _, err := db.Exec(q, args...); must(err) }
	schema, err := os.ReadFile("../logic/testdata/requirement_rules_contract.sql")
	must(err)
	exec(string(schema))
	exec("ALTER TABLE requirement_template_nodes ADD COLUMN default_task_rules jsonb, ADD FOREIGN KEY(template_phase_id) REFERENCES requirement_template_phases(id); ALTER TABLE requirement_template_node_skills ADD COLUMN created_by uuid, ADD COLUMN updated_by uuid, ADD COLUMN extra jsonb")
	// The same restrictive FK that prevents the old delete-and-recreate save.
	exec("CREATE TABLE workflow_node_bindings(id uuid PRIMARY KEY, template_id uuid REFERENCES requirement_templates(id), node_id uuid REFERENCES requirement_template_nodes(id), template_name text, node_name text, is_default boolean)")
	role := uuid.NewString()
	exec("INSERT INTO roles(id,role_key) VALUES ($1,'PD')", role)
	r := NewModelRequirementTemplateRepository(storex.NewSqlConnFromDB(db))
	input := RequirementTemplateWriteInput{TemplateKey: "test", Name: "模板", Version: 1, Status: "DRAFT", Phases: []RequirementTemplatePhaseWriteInput{{PhaseCode: "DESIGN", PhaseName: "设计", PhaseOrder: 1, Nodes: []RequirementTemplateNodeWriteInput{{NodeCode: "design", Title: "旧名称", RoleID: role, Series: "P", NodeType: "WORKFLOW_CARD", SortOrder: 1}}}}}
	tpl, err := r.Create(context.Background(), input)
	must(err)
	nodeID, phaseID := tpl.Phases[0].Nodes[0].ID, tpl.Phases[0].ID
	bindingID := uuid.NewString()
	exec("INSERT INTO workflow_node_bindings VALUES ($1,$2,$3,'模板','旧名称',true)", bindingID, tpl.ID, nodeID)
	input.Name = "新模板"
	input.Phases[0].Nodes[0].Title = "新名称"
	input.Phases[0].Nodes[0].DefaultTaskRules = `[{"ruleKey":"pd","workflowId":"example"}]`
	saved, err := r.Replace(context.Background(), tpl.ID, input)
	must(err)
	if saved.Phases[0].ID != phaseID || saved.Phases[0].Nodes[0].ID != nodeID {
		t.Fatal("existing identity changed")
	}
	var actualNode, title, templateName string
	var isDefault bool
	must(db.QueryRow("SELECT node_id,node_name,template_name,is_default FROM workflow_node_bindings WHERE id=$1", bindingID).Scan(&actualNode, &title, &templateName, &isDefault))
	if actualNode != nodeID || title != "旧名称" || templateName != "模板" || !isDefault {
		t.Fatal("legacy binding was unexpectedly rewritten")
	}
	// Saving again must not duplicate nodes or lose task configuration.
	saved, err = r.Replace(context.Background(), tpl.ID, input)
	must(err)
	if !strings.Contains(saved.Phases[0].Nodes[0].DefaultTaskRules, "example") {
		t.Fatal("task configuration lost")
	}
	// A later write failure must also roll back the template header.
	exec(`CREATE FUNCTION fail_template_node_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
      IF NEW.title='失败写入' THEN RAISE EXCEPTION 'injected failure'; END IF; RETURN NEW; END $$;
      CREATE TRIGGER fail_template_node_write BEFORE UPDATE ON requirement_template_nodes FOR EACH ROW EXECUTE FUNCTION fail_template_node_write()`)
	input.Name = "失败模板"
	input.Phases[0].Nodes[0].Title = "失败写入"
	if _, err = r.Replace(context.Background(), tpl.ID, input); err == nil {
		t.Fatal("expected injected write failure")
	}
	must(db.QueryRow("SELECT node_name,template_name FROM workflow_node_bindings WHERE id=$1", bindingID).Scan(&title, &templateName))
	if title != "旧名称" || templateName != "模板" {
		t.Fatal("legacy binding was unexpectedly rewritten")
	}
	input.Name = "新模板"
	input.Phases[0].Nodes[0].Title = "新名称"
	// Moving an existing node retains its binding and only replaces the removed phase.
	input.Phases[0].PhaseCode = "NEW_PHASE"
	saved, err = r.Replace(context.Background(), tpl.ID, input)
	must(err)
	if saved.Phases[0].Nodes[0].ID != nodeID || saved.Phases[0].ID == phaseID {
		t.Fatal("move lost node identity")
	}
	var oldPhaseCount int
	must(db.QueryRow("SELECT count(*) FROM requirement_template_phases WHERE id=$1", phaseID).Scan(&oldPhaseCount))
	if oldPhaseCount != 0 {
		t.Fatal("obsolete phase remains")
	}
	input.Phases[0].Nodes = nil
	saved, err = r.Replace(context.Background(), tpl.ID, input)
	must(err)
	if len(saved.Phases[0].Nodes) != 0 {
		t.Fatal("removed node remains")
	}
	var bindingCount int
	must(db.QueryRow("SELECT count(*) FROM workflow_node_bindings WHERE id=$1", bindingID).Scan(&bindingCount))
	if bindingCount != 0 {
		t.Fatal("legacy FK was not cleaned up")
	}
	// New nodes receive a fresh ID.
	input.Phases[0].Nodes = []RequirementTemplateNodeWriteInput{{NodeCode: "new", Title: "新增", RoleID: role, Series: "P", NodeType: "WORKFLOW_CARD", SortOrder: 1}}
	saved, err = r.Replace(context.Background(), tpl.ID, input)
	must(err)
	if saved.Phases[0].Nodes[0].ID == nodeID {
		t.Fatal("new node reused deleted identity")
	}
}
