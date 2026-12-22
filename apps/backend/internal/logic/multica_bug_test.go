package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
)

type multicaBugAssignees struct{ model.BugWorkItemsModel }

func (multicaBugAssignees) FindWorkItemIDsByAssignee(_ context.Context, bugID, userID string) ([]string, error) {
	if bugID == "bug" && userID == "executor" {
		return []string{"execution-item"}, nil
	}
	return nil, nil
}

func TestMulticaBugCreateAccessAndExistingBinding(t *testing.T) {
	for _, tc := range []struct {
		name, user, status string
		want               error
	}{
		{"reader cannot create", "creator", "handling", ErrAgentBugPermissionDenied},
		{"closed cannot create", "executor", "closed", ErrMulticaBugNotExecutable},
		{"assignee reopens existing issue", "executor", "reopened", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newMulticaCredentialMockDB(t)
			row := &model.Bugs{Id: "bug", Status: tc.status, CreatedBy: sql.NullString{String: "creator", Valid: true}, AssigneeUserId: sql.NullString{String: "executor", Valid: true}}
			service := &MulticaService{cfg: config.MulticaConf{IssueCreateEnabled: true}, ctx: &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{BugsModel: &visibilityBugsModel{byID: map[string]*model.Bugs{"bug": row}}, BugWorkItemsModel: multicaBugAssignees{}}}}
			if tc.want == nil {
				mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE bug_id=`).WithArgs("bug", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "bug_id", "state"}).AddRow("binding", "bug", "bound"))
			}
			result, err := service.CreateBugIssue(withScopedUser(tc.user, nil), tc.user, "bug", MulticaCreateIssueRequest{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && (!result.AlreadyBound || result.BugID != "bug") {
				t.Fatal(result)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMulticaBugWebhookDoesNotChangeStatus(t *testing.T) {
	updater := &fakeMulticaStatusUpdater{}
	binding := multicaWebhookBinding{BugID: "bug", CredentialID: "credential", CredentialUserID: "executor"}
	service := &MulticaService{cfg: config.MulticaConf{Enabled: true}, mcpCredentials: &fakeMulticaMCPCredentialStore{identity: multicaMCPIdentity{CredentialID: "credential", UserID: "executor"}}, webhookBindings: &fakeMulticaWebhookBindingStore{binding: binding}, statusUpdater: updater, missionStatusUpdater: updater}
	result, err := service.UpdateStatusFromWebhook(context.Background(), "test", MulticaStatusWebhookRequest{Workspace: "workspace", Identifier: "MUL-1", Status: "done"})
	if err != nil || result.Changed || result.WorkItemID != "bug" || updater.calls != 0 {
		t.Fatalf("result=%+v, calls=%d, err=%v", result, updater.calls, err)
	}
}
