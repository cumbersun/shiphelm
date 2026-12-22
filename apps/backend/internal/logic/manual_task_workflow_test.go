package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestManualWorkflowUsesCardRole(t *testing.T) {
	pd, ui := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	workflow, publication := "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"
	rules := []templaterules.Rule{
		{RuleKey: "ui", Title: "UI", RoleID: ui, TaskKind: "delivery"},
		{RuleKey: "pd", Title: "PD", RoleID: pd, TaskKind: "delivery", WorkflowID: workflow, WorkflowPublicationID: publication},
	}
	raw, _ := json.Marshal(rules)
	node := &model.RequirementNodes{RoleId: pd, DefaultTaskRules: sql.NullString{Valid: true, String: string(raw)}}
	rule, err := manualTaskWorkflowRule(node)
	if err != nil || rule.RuleKey != "pd" || rule.WorkflowPublicationID != publication {
		t.Fatalf("card PD role: %+v %v", rule, err)
	}
	node.RoleId = ui
	rule, err = manualTaskWorkflowRule(node)
	if err != nil || rule.WorkflowPublicationID != "" {
		t.Fatalf("UI inherited PD workflow: %+v %v", rule, err)
	}
	node.RoleId = "unmatched"
	rule, err = manualTaskWorkflowRule(node)
	if err != nil || rule.WorkflowPublicationID != "" {
		t.Fatalf("unmatched role inherited workflow: %+v %v", rule, err)
	}
	node.RoleId = pd
	rules[1].WorkflowPublicationID = ""
	raw, _ = json.Marshal(rules)
	node.DefaultTaskRules.String = string(raw)
	if _, err = manualTaskWorkflowRule(node); err == nil {
		t.Fatal("unpublished snapshot accepted")
	}
	rules[1].WorkflowPublicationID = publication
	other := rules[1]
	other.RuleKey = "pd2"
	other.WorkflowPublicationID = ui
	raw, _ = json.Marshal(append(rules, other))
	node.DefaultTaskRules.String = string(raw)
	if _, err = manualTaskWorkflowRule(node); err == nil {
		t.Fatal("ambiguous role workflow accepted")
	}
}

func TestTaskWorkflowRequiresAvailablePublication(t *testing.T) {
	for _, bound := range []bool{false, true} {
		t.Run(map[bool]string{false: "unbound", true: "bound"}[bound], func(t *testing.T) {
			l, mock, done := newTaskLinkageQualityReviewTestLogic(t)
			defer done()
			mock.ExpectQuery("SELECT EXISTS.*workflow_publications").WithArgs("publication", "", "").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(bound))
			if bound {
				mock.ExpectExec("UPDATE work_items SET workflow_publication_id").WithArgs("publication", "task").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			err := l.associateTaskWorkflow("task", templaterules.Rule{WorkflowPublicationID: "publication"})
			if (err == nil) != bound {
				t.Fatalf("bound=%v error=%v", bound, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func workflowTaskBindingDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	// These single-threaded SQLite tests cover task bindings. PostgreSQL row
	// locking is covered by the member-linkage PostgreSQL integration tests.
	if err := db.Callback().Raw().Before("gorm:raw").Register("test:node-lock", func(tx *gorm.DB) {
		if tx.Statement.SQL.String() == "SELECT id FROM requirement_nodes WHERE id = ? FOR UPDATE" {
			query := strings.TrimSuffix(tx.Statement.SQL.String(), " FOR UPDATE")
			tx.Statement.SQL.Reset()
			tx.Statement.SQL.WriteString(query)
		}
	}); err != nil {
		t.Fatal(err)
	}
	conn, _ := db.DB()
	t.Cleanup(func() { conn.Close() })
	for _, statement := range []string{
		`CREATE TABLE workflows(id text,scope_type text,deleted_at datetime)`,
		`CREATE TABLE workflow_publications(id text,workflow_id text)`,
		`CREATE TABLE workflow_node_bindings(workflow_id text,template_id text,node_id text,is_default boolean)`,
		`CREATE TABLE requirements(id text,template_id text)`,
		`CREATE TABLE requirement_template_phases(id text,template_id text,phase_code text,deleted_at datetime)`,
		`CREATE TABLE requirement_template_nodes(id text,template_phase_id text,node_code text,deleted_at datetime)`,
		`CREATE TABLE requirement_phases(id text,phase_code text)`,
		`CREATE TABLE requirement_nodes(id text,requirement_id text,requirement_phase_id text,node_code text)`,
		`CREATE TABLE work_items(id text,requirement_id text,requirement_node_id text,workflow_publication_id text,extra text,source_task_rule_key text,work_item_type text,title text,assignee_user_id text,status text,created_at datetime,updated_at datetime,task_kind text,task_sub_type text,release_tag text,deleted_at datetime)`,
		`INSERT INTO workflows VALUES('workflow','ORGANIZATION',NULL)`,
		`INSERT INTO workflow_publications VALUES('44444444-4444-4444-8444-444444444444','workflow')`,
		`INSERT INTO workflow_node_bindings VALUES('workflow','template','template-node',true)`,
		`INSERT INTO requirements VALUES('requirement','template')`,
		`INSERT INTO requirement_template_phases VALUES('template-phase','template','DESIGN',NULL)`,
		`INSERT INTO requirement_template_nodes VALUES('template-node','template-phase','design',NULL)`,
		`INSERT INTO requirement_phases VALUES('phase','DESIGN')`,
		`INSERT INTO requirement_nodes VALUES('node','requirement','phase','design')`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db
}

// Exercise publication validation against a database. Legacy bindings and template
// identity changes must not override the selected task rule.
func TestTaskWorkflowUsesPublicationWithoutReverseBindingSQL(t *testing.T) {
	for _, tc := range []struct {
		name, change string
		allowed      bool
	}{
		{"bound", "", true},
		{"nondefault binding", "UPDATE workflow_node_bindings SET is_default=false", true},
		{"wrong template", "UPDATE requirements SET template_id='another-template'", true},
		{"wrong node", "UPDATE requirement_template_nodes SET node_code='another-node'", true},
		{"wrong phase", "UPDATE requirement_template_phases SET phase_code='IMPLEMENT'", true},
		{"unbound", "DELETE FROM workflow_node_bindings", true},
		{"deleted workflow", "UPDATE workflows SET deleted_at=CURRENT_TIMESTAMP", false},
		{"personal workflow", "UPDATE workflows SET scope_type='PERSONAL'", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := workflowTaskBindingDB(t)
			if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id) VALUES('task','requirement','node')`).Error; err != nil {
				t.Fatal(err)
			}
			if tc.change != "" {
				if err := db.Exec(tc.change).Error; err != nil {
					t.Fatal(err)
				}
			}
			l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
			err := l.associateTaskWorkflow("task", templaterules.Rule{WorkflowPublicationID: "44444444-4444-4444-8444-444444444444"})
			if (err == nil) != tc.allowed {
				t.Fatalf("error=%v", err)
			}
			var publication string
			db.Raw(`SELECT COALESCE(workflow_publication_id,'') FROM work_items WHERE id='task'`).Scan(&publication)
			if (publication != "") != tc.allowed {
				t.Fatalf("publication=%s", publication)
			}
		})
	}
}

type manualWorkflowSQLItems struct {
	model.WorkItemsModel
	db       *gorm.DB
	inserted *model.WorkItems
}

func (s *manualWorkflowSQLItems) Insert(_ context.Context, wi *model.WorkItems) (sql.Result, error) {
	s.inserted = wi
	return ruleResult(1), s.db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,extra,source_task_rule_key) VALUES(?,?,?,?,?)`, wi.Id, wi.RequirementId, wi.RequirementNodeId, wi.Extra, wi.SourceTaskRuleKey).Error
}

func TestManualWorkflowCreatePersistsBindingAndPreservesManualLifecycle(t *testing.T) {
	for _, role := range []string{"pd", "ui"} {
		t.Run(role, func(t *testing.T) {
			db := workflowTaskBindingDB(t)
			if err := db.Exec("DELETE FROM workflow_node_bindings").Error; err != nil {
				t.Fatal(err)
			}
			pd, ui := "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
			cardRole := pd
			if role == "ui" {
				cardRole = ui
			}
			node := &model.RequirementNodes{Id: "node", RoleId: cardRole, NodeCode: "design", DefaultTaskRules: sql.NullString{Valid: true, String: `[{"ruleKey":"ui","title":"UI","roleId":"` + ui + `","taskKind":"delivery"},{"ruleKey":"pd","title":"PD","roleId":"` + pd + `","taskKind":"delivery","workflowPublicationId":"44444444-4444-4444-8444-444444444444"}]`}}
			items := &manualWorkflowSQLItems{db: db}
			sc := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{RequirementNodesModel: manualTypeNodeStore{node: node}, WorkItemsModel: items}}
			service := NewWorkItemService(context.Background(), sc)
			wi, gotRole, err := service.createRow(&types.CreateWorkItemRequest{RequirementId: "requirement", RequirementNodeId: "node", Title: "手动任务"}, false)
			if err != nil {
				t.Fatal(err)
			}
			if gotRole != cardRole || wi.SourceTaskRuleKey.Valid {
				t.Fatalf("manual role/lifecycle changed: %+v %s", wi, gotRole)
			}
			var publication string
			if err := db.Raw(`SELECT COALESCE(workflow_publication_id,'') FROM work_items WHERE id=?`, wi.Id).Scan(&publication).Error; err != nil {
				t.Fatal(err)
			}
			if (publication != "") != (role == "pd") {
				t.Fatalf("role=%s publication=%s", role, publication)
			}
			if role == "pd" {
				eligible, err := service.isQualityReviewSourceRuleEligible(node, wi)
				if err != nil || eligible {
					t.Fatalf("manual workflow spawned legacy review: %v %v", eligible, err)
				}
				historical := *wi
				historical.Extra = "{}"
				eligible, err = service.isQualityReviewSourceRuleEligible(node, &historical)
				if err != nil || !eligible {
					t.Fatalf("historical manual behavior changed: %v %v", eligible, err)
				}
				_, _, err = service.createRow(&types.CreateWorkItemRequest{RequirementId: "requirement", RequirementNodeId: "node", Title: "绕过流程", Status: "completed"}, false)
				if err == nil {
					t.Fatal("allowed completed creation bypass")
				}
			}
		})
	}
}

func (s *manualWorkflowSQLItems) FindOne(context.Context, string) (*model.WorkItems, error) {
	return nil, model.ErrNotFound
}

type workflowRoleStore struct{ model.RolesModel }

func (workflowRoleStore) FindOneByRoleKey(_ context.Context, key string) (*model.Roles, error) {
	id := "11111111-1111-4111-8111-111111111111"
	if key == "UI" {
		id = "22222222-2222-4222-8222-222222222222"
	}
	return &model.Roles{Id: id, RoleKey: key}, nil
}

func TestAutomaticWorkflowUsesEachRuleRole(t *testing.T) {
	for _, mode := range []string{"initial", "member added"} {
		t.Run(mode, func(t *testing.T) {
			db := workflowTaskBindingDB(t)
			if err := db.Exec("DELETE FROM workflow_node_bindings").Error; err != nil {
				t.Fatal(err)
			}
			rules := []templaterules.Rule{
				{RuleKey: "pd", Title: "PD", RoleID: "11111111-1111-4111-8111-111111111111", TaskKind: "delivery", WorkflowPublicationID: "44444444-4444-4444-8444-444444444444"},
				{RuleKey: "ui", Title: "UI", RoleID: "22222222-2222-4222-8222-222222222222", TaskKind: "delivery"},
			}
			raw, _ := json.Marshal(rules)
			node := &model.RequirementNodes{Id: "node", NodeCode: "design", RoleId: rules[0].RoleID, DefaultTaskRules: sql.NullString{Valid: true, String: string(raw)}}
			sc := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{RequirementNodesModel: ruleNodesFake{nodes: []*model.RequirementNodes{node}}, WorkItemsModel: &manualWorkflowSQLItems{db: db}, RolesModel: workflowRoleStore{}}}
			l := NewLifecycleAPILogic(context.Background(), sc)
			// One person may hold both roles; only the PD task gets the workflow.
			if mode == "initial" {
				made, err := l.autoCreateWorkItems("requirement", []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "PD", Users: []string{"same-user"}}, {RoleKey: "UI", Users: []string{"same-user"}}})
				if err != nil || len(made) != 2 {
					t.Fatalf("created=%d err=%v", len(made), err)
				}
			} else {
				for _, rule := range rules {
					if err := l.insertRuleGeneratedWorkItem("requirement", "node", "design", "", rule, "same-user"); err != nil {
						t.Fatal(err)
					}
				}
			}
			var rows []struct {
				SourceTaskRuleKey string
				Publication       string
			}
			if err := db.Raw(`SELECT source_task_rule_key,COALESCE(workflow_publication_id,'') AS publication FROM work_items`).Scan(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 {
				t.Fatalf("rows=%+v", rows)
			}
			for _, row := range rows {
				if (row.Publication != "") != (row.SourceTaskRuleKey == "pd") {
					t.Fatalf("wrong role binding: %+v", row)
				}
			}
		})
	}
}

func TestManualWorkflowInvalidPublicationRollsBackTask(t *testing.T) {
	db := workflowTaskBindingDB(t)
	if err := db.Exec(`DELETE FROM workflow_publications`).Error; err != nil {
		t.Fatal(err)
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		node := &model.RequirementNodes{RoleId: "11111111-1111-4111-8111-111111111111", DefaultTaskRules: sql.NullString{Valid: true, String: `[{"ruleKey":"pd","title":"PD","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery","workflowPublicationId":"44444444-4444-4444-8444-444444444444"}]`}}
		sc := &svc.ServiceContext{DefaultDB: tx, ModelStores: svc.ModelStores{RequirementNodesModel: manualTypeNodeStore{node: node}, WorkItemsModel: &manualWorkflowSQLItems{db: tx}}}
		_, _, err := NewWorkItemService(context.Background(), sc).createRow(&types.CreateWorkItemRequest{RequirementId: "requirement", RequirementNodeId: "node", Title: "不应留下任务"}, false)
		return err
	})
	if err == nil {
		t.Fatal("unbound workflow accepted")
	}
	var count int64
	db.Table("work_items").Count(&count)
	if count != 0 {
		t.Fatalf("failed creation persisted %d tasks", count)
	}
}

func TestTaskWorkflowDoesNotIgnoreUnpinnedConfiguration(t *testing.T) {
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{})
	if err := l.associateTaskWorkflow("task", templaterules.Rule{}); err != nil {
		t.Fatal(err)
	}
	if err := l.associateTaskWorkflow("task", templaterules.Rule{WorkflowID: "workflow"}); err == nil {
		t.Fatal("configured workflow silently lost")
	}
}

func TestTaskWorkflowRejectsMismatchedPublication(t *testing.T) {
	db := workflowTaskBindingDB(t)
	l := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	err := l.associateTaskWorkflow("task", templaterules.Rule{WorkflowID: "another-workflow", WorkflowPublicationID: "44444444-4444-4444-8444-444444444444"})
	if err == nil {
		t.Fatal("publication from another workflow accepted")
	}
}
