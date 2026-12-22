package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/templaterules"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/DATA-DOG/go-sqlmock"
	"strings"
	"testing"
	"time"
)

func TestWorkflowPinsPublicationAndReusesTaskRule(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	const workflow = "11111111-1111-4111-8111-111111111111"
	const pub = "22222222-2222-4222-8222-222222222222"
	graph := `{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}}],"edges":[]}`
	mock.ExpectQuery("SELECT p.id,p.workflow_id,p.version,p.graph FROM workflow_publications").WithArgs(workflow).WillReturnRows(sqlmock.NewRows([]string{"id", "workflow_id", "version", "graph"}).AddRow(pub, workflow, 3, []byte(graph)))
	raw, err := l.pinWorkflowRules(`[{"ruleKey":"pd","title":"设计","roleId":"` + workflow + `","taskKind":"delivery","workflowId":"` + workflow + `"}]`)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := templaterules.Parse(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	if rules[0].WorkflowPublicationID != pub || rules[0].PublicationVersion != 3 {
		t.Fatal(raw)
	}
	mock.ExpectQuery("SELECT EXISTS.*workflow_publications").WithArgs(pub, workflow, workflow).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec("UPDATE work_items SET workflow_publication_id").WithArgs(pub, "task").WillReturnResult(sqlmock.NewResult(0, 1))
	if err = l.associateTaskWorkflow("task", rules[0]); err != nil {
		t.Fatal(err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
func TestTypeSwitchPinsWorkflowPublicationOntoTargetRules(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	const workflow = "11111111-1111-4111-8111-111111111111"
	const pub = "22222222-2222-4222-8222-222222222222"
	graph := `{"nodes":[{"id":"a","type":"agent","outputs":[{"id":"form","type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}}],"edges":[]}`
	mock.ExpectQuery("SELECT p.id,p.workflow_id,p.version,p.graph FROM workflow_publications").WithArgs(workflow).WillReturnRows(sqlmock.NewRows([]string{"id", "workflow_id", "version", "graph"}).AddRow(pub, workflow, 3, []byte(graph)))
	tpl := &typeSwitchTemplate{Nodes: []typeSwitchTemplateNode{{
		NodeCode:  "implement_1",
		RulesJSON: `[{"ruleKey":"implement_1","title":"开发联调","roleId":"` + workflow + `","taskKind":"delivery","workflowId":"` + workflow + `"}]`,
		Rules:     []typeSwitchRule{{RuleKey: "implement_1", Title: "开发联调", RoleID: workflow, RoleKey: "DEV", TaskKind: "delivery", WorkflowID: workflow}},
	}}}
	if err := l.pinTypeSwitchTemplateRules(tpl); err != nil {
		t.Fatal(err)
	}
	if tpl.Nodes[0].Rules[0].WorkflowPublicationID != pub || tpl.Nodes[0].Rules[0].PublicationVersion != 3 || tpl.Nodes[0].Rules[0].RoleKey != "DEV" {
		t.Fatalf("pinned rule = %+v", tpl.Nodes[0].Rules[0])
	}
	if !strings.Contains(tpl.Nodes[0].RulesJSON, `"workflowPublicationId":"`+pub+`"`) {
		t.Fatalf("node rules lost the publication: %s", tpl.Nodes[0].RulesJSON)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowSourceDoesNotCreateLegacyQualityReview(t *testing.T) {
	service := &WorkItemService{}
	node := &model.RequirementNodes{DefaultTaskRules: sql.NullString{Valid: true, String: `[{"ruleKey":"pd","title":"设计","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery","workflowPublicationId":"22222222-2222-4222-8222-222222222222"}]`}}
	source := &model.WorkItems{SourceTaskRuleKey: sql.NullString{Valid: true, String: "pd"}}
	eligible, err := service.isQualityReviewSourceRuleEligible(node, source)
	if err != nil || eligible {
		t.Fatalf("workflow spawned legacy review: %v %v", eligible, err)
	}
}

func TestWorkflowWriteRejectsNonAssigneeBeforeBusinessMutation(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	l.ctx = context.WithValue(l.ctx, ctxkey.UserIDKey, "other")
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id FROM work_items.*FOR UPDATE").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("task"))
	now := time.Now()
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("task").WillReturnRows(linkageWorkItemTestRows().AddRow("task", "req", "node", nil, "requirement", "设计", "", "owner", "pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil))
	mock.ExpectRollback()
	called := false
	_, err := l.WorkflowExecution("task", "", true, func(*we.Runtime) (we.Values, error) { called = true; return nil, nil })
	var denied *we.Error
	if !errors.As(err, &denied) || denied.Status != 403 || called {
		t.Fatalf("unauthorized mutation: %v called=%v", err, called)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkflowReadRejectsNonAssigneeBeforeDraftDisclosure(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	l.ctx = context.WithValue(l.ctx, ctxkey.UserIDKey, "other")
	now := time.Now()
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("task").WillReturnRows(linkageWorkItemTestRows().AddRow("task", "req", "node", nil, "requirement", "设计", "", "owner", "pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil))
	called := false
	_, err := l.WorkflowExecution("task", "", false, func(*we.Runtime) (we.Values, error) { called = true; return nil, nil })
	var denied *we.Error
	if !errors.As(err, &denied) || denied.Status != 403 || called {
		t.Fatalf("unauthorized mutation: %v called=%v", err, called)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
