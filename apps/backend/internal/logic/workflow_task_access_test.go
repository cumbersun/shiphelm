package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	we "gateai_aicp/apps/backend/internal/workflowexecution"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
	"time"
)

type workflowAccessRequirements struct{ model.RequirementsModel }

func (workflowAccessRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: "req-1", Status: "IN_PROGRESS", CreatedBy: sql.NullString{String: "user", Valid: true}, Extra: "{}"}, nil
}

func TestWorkflowTaskAccessMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, owner, publication string
		allowed                  bool
	}{
		{"non assignee", "other", "pub", false},
		{"ordinary task remains readable", "other", "", true},
		{"unassigned workflow", "", "pub", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()
			l.ctx = context.WithValue(l.ctx, ctxkey.UserIDKey, "user")
			l.ctx = context.WithValue(l.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			l.svcCtx.RequirementsModel = workflowAccessRequirements{}
			now := time.Now()
			mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("task").WillReturnRows(linkageWorkItemTestRows().AddRow("task", "req-1", "node", nil, "requirement", "设计", "", tc.owner, "pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil))
			mock.ExpectQuery("SELECT COALESCE.*workflow_publication_id.*FROM work_items").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"publication_id"}).AddRow(tc.publication))
			// The access response must never read an instance, step, draft or conversation.
			called := false
			got, err := l.WorkflowTask("task", func(*we.Runtime) (we.Values, error) { called = true; return nil, nil })
			if err != nil || called {
				t.Fatalf("err=%v disclosed runtime=%v", err, called)
			}
			raw, _ := json.Marshal(got)
			var view struct {
				Access struct {
					HasWorkflow bool   `json:"hasWorkflow"`
					Allowed     bool   `json:"allowed"`
					Reason      string `json:"reason"`
				} `json:"access"`
				Publication any `json:"publication"`
				Instance    any `json:"instance"`
			}
			if err = json.Unmarshal(raw, &view); err != nil {
				t.Fatal(err)
			}
			if view.Access.HasWorkflow != (tc.publication != "") || view.Access.Allowed != tc.allowed || view.Publication != nil || view.Instance != nil {
				t.Fatalf("%s", raw)
			}
			if !tc.allowed && view.Access.Reason == "" {
				t.Fatalf("missing denial reason: %s", raw)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWorkflowTaskAssigneeCanReadRuntime(t *testing.T) {
	l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
	defer closeDB()
	l.ctx = context.WithValue(l.ctx, ctxkey.UserIDKey, "user")
	l.svcCtx.RequirementsModel = workflowAccessRequirements{}
	now := time.Now()
	mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("task").WillReturnRows(linkageWorkItemTestRows().AddRow("task", "req-1", "node", nil, "requirement", "设计", "", "user", "completed", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil))
	mock.ExpectQuery("SELECT COALESCE.*workflow_publication_id.*FROM work_items").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"publication_id"}).AddRow("pub"))
	mock.ExpectQuery("SELECT p.id,p.workflow_id,p.version,p.graph").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"id", "workflow_id", "version", "graph"}).AddRow("pub", "wf", 1, []byte(`{"nodes":[]}`)))
	called := false
	result, err := l.WorkflowTask("task", func(rt *we.Runtime) (we.Values, error) {
		called = true
		return we.Values{"workItemId": rt.TaskID, "publication": rt.Publication, "instance": nil}, nil
	})
	if err != nil || !called || result["access"].(we.Values)["allowed"] != true {
		t.Fatalf("result=%v err=%v called=%v", result, err, called)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type workflowPolicyRequirements struct {
	workflowAccessRequirements
	lead string
}

func (m workflowPolicyRequirements) FindOne(ctx context.Context, id string) (*model.Requirements, error) {
	row, err := m.workflowAccessRequirements.FindOne(ctx, id)
	row.LeadBusinessId = sql.NullString{String: m.lead, Valid: m.lead != ""}
	return row, err
}

func TestWorkflowUsesCollaborationBusinessPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, controlled, lead string
		hidden                 bool
	}{
		{"controlled business", "gatepay", "gatepay", false},
		{"other business", "gatepay", "other", true},
		{"no lead business", "gatepay", "", true},
		{"unconfigured policy", "", "other", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, mock, closeDB := newTaskLinkageQualityReviewTestLogic(t)
			defer closeDB()
			l.ctx = context.WithValue(l.ctx, ctxkey.UserIDKey, "user")
			l.svcCtx.RequirementsModel = workflowPolicyRequirements{lead: tc.lead}
			l.svcCtx.Config.RequirementInteractionPolicy.ControlledBusinessLineID = tc.controlled
			// Match legacy collaboration confirmation, independently of tag-panel hiding.
			l.svcCtx.Config.RequirementInteractionPolicy.HideGatePayOutsideControlledBusinessLine = false
			now := time.Now()
			mock.ExpectQuery(`select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs("task").WillReturnRows(linkageWorkItemTestRows().AddRow("task", "req-1", "node", nil, "requirement", "设计", "", "user", "pending", nil, nil, nil, nil, nil, nil, "{}", now, now, nil, nil, nil, nil, nil, nil, nil))
			mock.ExpectQuery("SELECT p.id,p.workflow_id,p.version,p.graph").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"id", "workflow_id", "version", "graph"}).AddRow("pub", "wf", 1, []byte(`{"nodes":[]}`)))
			called := false
			_, err := l.WorkflowExecution("task", "", false, func(r *we.Runtime) (we.Values, error) {
				called = true
				if r.HideGatePay != tc.hidden {
					t.Fatalf("hide=%v want=%v", r.HideGatePay, tc.hidden)
				}
				return we.Values{}, nil
			})
			if err != nil || !called {
				t.Fatalf("err=%v called=%v", err, called)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
