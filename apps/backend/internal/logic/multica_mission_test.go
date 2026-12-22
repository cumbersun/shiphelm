package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/multica"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"net/http"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/types"
)

func TestMulticaMissionExecutionPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, kind, status, owner, user string
		want                            error
	}{
		{"owner", "normal", "pending", "u", "u", nil},
		{"running", "normal", "in_progress", "u", "u", nil},
		{"other", "normal", "pending", "u", "v", ErrMissionPermissionDenied},
		{"unassigned", "normal", "pending", "", "u", ErrMissionPermissionDenied},
		{"anonymous", "normal", "pending", "", "", ErrMissionPermissionDenied},
		{"done", "normal", "completed", "u", "u", ErrMissionInvalidInput},
		{"canceled", "normal", "canceled", "u", "u", ErrMissionInvalidInput},
		{"acceptance", "acceptance", "pending", "u", "u", ErrMissionInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateMulticaMissionExecution(&types.MissionData{TaskType: tc.kind, Status: tc.status, AssigneeUserID: tc.owner}, tc.user)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error %v want %v", err, tc.want)
			}
		})
	}
}

func TestMulticaMissionRequestContext(t *testing.T) {
	start, end := "2026-11-16", "2026-11-19"
	mission := &types.MissionData{ID: "mission-1", MissionNo: "MIS-11304", Title: "临时任务", Description: "已保存的描述", TaskType: "normal", Priority: "P1", AssigneeUserID: "owner-1", PlannedStartAt: &start, PlannedEndAt: &end, Businesses: []types.MissionBusinessData{{BusinessID: "biz-1", BusinessType: "LEAD"}}}
	req := buildMulticaMissionIssueRequest(mission, []multicaIssueArtifactRef{{Title: "文档", Address: "https://codrive.test/artifact/1"}}, "https://codrive.test", MulticaCreateIssueRequest{WorkspaceID: "ws", AgentID: "agent"})
	raw, _ := json.Marshal(req)
	if req.Title != "[Codrive] MIS-11304 临时任务" || req.OriginID != mission.ID || req.OriginType != "codrive" || req.WorkItemID != "" {
		t.Fatalf("request %s", raw)
	}
	for _, value := range []string{"mission-1", "已保存的描述", "owner-1", "biz-1", "P1", start, end, "https://codrive.test/artifact/1", "codrive.mission.get", "codrive.artifact.save", "target.type=mission", "mission_id=mission-1", "历史字段 work_item_id 和 origin_id"} {
		if !strings.Contains(req.Description, value) {
			t.Errorf("missing %s in %s", value, req.Description)
		}
	}
	if strings.Contains(req.Description, "需求测试") {
		t.Fatal(req.Description)
	}
}

func TestMulticaMissionWebhookDispatch(t *testing.T) {
	credentials := &fakeMulticaMCPCredentialStore{identity: multicaMCPIdentity{CredentialID: "credential-1", UserID: "user-1"}}
	workItemUpdater, missionUpdater := &fakeMulticaStatusUpdater{}, &fakeMulticaStatusUpdater{changed: true}
	service := &MulticaService{cfg: config.MulticaConf{Enabled: true}, mcpCredentials: credentials, webhookBindings: &fakeMulticaWebhookBindingStore{binding: multicaWebhookBinding{MissionID: "mission-1", CredentialID: "credential-1", CredentialUserID: "user-1"}}, statusUpdater: workItemUpdater, missionStatusUpdater: missionUpdater}
	result, err := service.UpdateStatusFromWebhook(context.Background(), "secret", MulticaStatusWebhookRequest{Workspace: "ws", Identifier: "MUL-1", Status: "done"})
	if err != nil || !result.Changed || result.WorkItemID != "mission-1" || workItemUpdater.calls != 0 || missionUpdater.itemID != "mission-1" || missionUpdater.status != "completed" {
		t.Fatalf("result=%+v error=%v mission=%+v workItem=%+v", result, err, missionUpdater, workItemUpdater)
	}
	raw, _ := json.Marshal(result)
	if string(raw) != `{"work_item_id":"mission-1","status":"completed","changed":true}` {
		t.Fatal(string(raw))
	}
	missionUpdater.err = ErrMissionPermissionDenied
	_, err = service.UpdateStatusFromWebhook(context.Background(), "secret", MulticaStatusWebhookRequest{Workspace: "ws", Identifier: "MUL-1", Status: "done"})
	if !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatal(err)
	}
}

func expectMulticaMissionRow(mock sqlmock.Sqlmock, status, kind string) {
	mock.ExpectQuery(`SELECT .* FROM "missions"`).WillReturnRows(sqlmock.NewRows([]string{"id", "space_id", "mission_no", "title", "description", "status", "task_type"}).AddRow("mission-1", "space", "11304", "临时任务", "保存的描述", status, kind))
}
func expectMulticaMissionMembers(mock sqlmock.Sqlmock, owner string) {
	rows := sqlmock.NewRows([]string{"mission_id", "user_id", "member_type"})
	if owner != "" {
		rows.AddRow("mission-1", owner, "OWNER")
	}
	mock.ExpectQuery(`SELECT .* FROM "mission_members"`).WillReturnRows(rows)
}
func expectMulticaMissionDetail(mock sqlmock.Sqlmock, status, kind, owner string) {
	expectMulticaMissionRow(mock, status, kind)
	mock.ExpectQuery(`SELECT .* FROM "mission_business"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "business_id", "business_type"}))
	expectMulticaMissionMembers(mock, owner)
	if owner != "" {
		mock.ExpectQuery(`SELECT .* FROM "users"`).WillReturnRows(sqlmock.NewRows([]string{"id", "username"}).AddRow(owner, "经办人"))
	}
}

func TestMissionBindingChecksVisibilityBeforeReadingBinding(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	service := &MulticaService{ctx: &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)}}}
	expectMulticaMissionRow(mock, "pending", "normal")
	expectMulticaMissionMembers(mock, "owner")
	_, err := service.MissionBinding(context.Background(), "outsider", "mission-1")
	if !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMissionCreateChecksOwnerEvenForAdministrators(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	service := &MulticaService{cfg: config.MulticaConf{IssueCreateEnabled: true}, ctx: &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)}}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	expectMulticaMissionDetail(mock, "pending", "normal", "owner")
	_, err := service.CreateMissionIssue(ctx, "admin", "mission-1", MulticaCreateIssueRequest{})
	if !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMissionBindingReadsNullableTargetAndCompletedTask(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	service := &MulticaService{ctx: &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{MissionsModel: model.NewMissionModel(db)}}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	expectMulticaMissionDetail(mock, "completed", "normal", "")
	mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE mission_id=`).WithArgs("mission-1", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "mission_id", "work_item_id", "requirement_node_id", "state"}).AddRow("binding", "mission-1", nil, nil, "bound"))
	binding, err := service.MissionBinding(ctx, "admin", "mission-1")
	if err != nil || binding.MissionID != "mission-1" || binding.WorkItemID != "" || binding.RequirementNodeID != "" {
		t.Fatalf("binding=%+v err=%v", binding, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMissionCallbackLocksAndProtectsCompletedState(t *testing.T) {
	for _, tc := range []struct {
		name, status, owner string
		want                error
	}{
		{"completed", "completed", "owner", nil},
		{"same state", "in_progress", "owner", nil},
		{"canceled", "canceled", "owner", nil},
		{"lost owner", "in_progress", "other", ErrMissionPermissionDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newMulticaCredentialMockDB(t)
			service := &missionMulticaStatusUpdater{ctx: &svc.ServiceContext{DefaultDB: db}}
			mock.ExpectBegin()
			mock.ExpectQuery(`SELECT .* FROM "missions".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "task_type"}).AddRow("mission-1", tc.status, "normal"))
			expectMulticaMissionRow(mock, tc.status, "normal")
			expectMulticaMissionMembers(mock, tc.owner)
			if tc.want == nil {
				expectMulticaMissionDetail(mock, tc.status, "normal", tc.owner)
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}
			changed, err := service.UpdateStatus(context.Background(), "owner", "mission-1", "in_progress")
			if changed || !errors.Is(err, tc.want) {
				t.Fatalf("changed=%v err=%v", changed, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

type missionCreateClient struct {
	fakeMulticaClient
	calls   int
	request multica.IssueRequest
	err     error
}

func (c *missionCreateClient) CreateIssue(_ context.Context, _, _, _, _ string, req multica.IssueRequest) (multica.Issue, *http.Response, error) {
	c.calls++
	c.request = req
	return multica.Issue{ID: "remote", Identifier: "MUL-1"}, nil, c.err
}

func TestMissionSharedCreateAndRetryContract(t *testing.T) {
	for _, tc := range []struct {
		name      string
		remoteErr error
		retry     bool
	}{
		{"success", nil, false}, {"failure", &multica.Error{Status: 502, PublicMessage: "agent offline"}, false},
		{"duplicate", &multica.Error{Status: 409, Code: "active_duplicate_issue", Issue: &multica.Issue{ID: "remote", Identifier: "MUL-1"}}, false},
		{"retry failed mission", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := newMulticaCredentialMockDB(t)
			cipher, err := multica.Encrypt("remote-token", "test-key")
			if err != nil {
				t.Fatal(err)
			}
			client := &missionCreateClient{fakeMulticaClient: fakeMulticaClient{workspaces: []multica.Resource{{ID: "workspace", Slug: "quality", Name: "Quality"}}, agents: []multica.Resource{{ID: "agent", Name: "Agent"}}}, err: tc.remoteErr}
			service := &MulticaService{ctx: &svc.ServiceContext{DefaultDB: db}, cfg: config.MulticaConf{CredentialKey: "test-key", EndpointProfile: "test", BaseURL: "https://multica.test"}, client: client, mcpCredentials: &fakeMulticaMCPCredentialStore{credential: multicaMCPCredential{Secret: "managed"}}}
			expectBinding := func() {
				rows := sqlmock.NewRows([]string{"id", "mission_id", "state"})
				if tc.retry {
					rows.AddRow("binding-failed", "mission-1", string(MulticaBindingFailed))
				}
				mock.ExpectQuery(`SELECT .* FROM "work_item_multica_bindings" WHERE mission_id=`).WithArgs("mission-1", 1).WillReturnRows(rows)
			}
			expectBinding()
			mock.ExpectQuery(`SELECT .* FROM "user_integration_credentials"`).WillReturnRows(sqlmock.NewRows([]string{"secret_ciphertext", "status", "endpoint_profile"}).AddRow(cipher, "valid", "test"))
			expectBinding()
			if tc.retry {
				mock.ExpectExec(`UPDATE work_item_multica_bindings SET requirement_node_id=`).WithArgs(nil, "test", "workspace", "quality", nil, "agent", MulticaIssueTodo, MulticaBindingCreating, sqlmock.AnyArg(), sqlmock.AnyArg(), "owner", "binding-failed", MulticaBindingFailed).WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectExec(`INSERT INTO work_item_multica_bindings`).WithArgs(sqlmock.AnyArg(), nil, nil, "mission-1", nil, "test", "workspace", "quality", nil, "agent", MulticaIssueTodo, MulticaBindingCreating, sqlmock.AnyArg(), sqlmock.AnyArg(), "owner").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if tc.name == "duplicate" {
				mock.ExpectQuery(`SELECT .*id.* FROM "work_item_multica_bindings"`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}
			if tc.name == "failure" {
				mock.ExpectExec(`UPDATE work_item_multica_bindings SET state=`).WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectExec(`UPDATE work_item_multica_bindings SET remote_issue_id=`).WithArgs("remote", "MUL-1", "https://multica.test/quality/issues/MUL-1", MulticaBindingBound, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			binding, err := service.createIssueForTarget(context.Background(), "owner", multicaBindingTarget{MissionID: "mission-1"}, MulticaCreateIssueRequest{WorkspaceID: "workspace", WorkspaceSlug: "untrusted", AgentID: "agent", StartImmediately: true}, func() (multica.IssueRequest, error) {
				return multica.IssueRequest{Title: "Mission", OriginType: "codrive", OriginID: "mission-1"}, nil
			})
			if tc.name == "failure" {
				if !errors.Is(err, tc.remoteErr) {
					t.Fatal(err)
				}
			} else if err != nil || binding.MissionID != "mission-1" || binding.WorkItemID != "" || binding.AlreadyBound != (tc.name == "duplicate") {
				t.Fatalf("%+v %v", binding, err)
			}
			if tc.retry && binding.ID != "binding-failed" {
				t.Fatalf("failed binding was not reused: %+v", binding)
			}
			if client.calls != 1 || client.request.WorkItemID != "mission-1" || client.request.OriginID != "mission-1" || client.request.OriginType != "codrive" || !client.request.RequireOrigin || client.request.Status != "todo" || client.request.WorkspaceSlug != "quality" {
				t.Fatalf("client=%+v", client)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestMissionCallbackCommitsBusinessStatus(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	updater := &missionMulticaStatusUpdater{ctx: &svc.ServiceContext{DefaultDB: db}}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "missions".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "task_type"}).AddRow("mission-1", "pending", "normal"))
	// Get and Patch each recheck visibility through the ordinary Mission service.
	expectMulticaMissionRow(mock, "pending", "normal")
	expectMulticaMissionMembers(mock, "owner")
	expectMulticaMissionDetail(mock, "pending", "normal", "owner")
	expectMulticaMissionRow(mock, "pending", "normal")
	expectMulticaMissionMembers(mock, "owner")
	expectMulticaMissionRow(mock, "pending", "normal")
	mock.ExpectQuery(`SELECT .* FROM "mission_business"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id"}))
	expectMulticaMissionMembers(mock, "owner")
	mock.ExpectExec(`UPDATE "missions" SET .*"completed_at"=.*"status"=`).WillReturnResult(sqlmock.NewResult(0, 1))
	expectMulticaMissionRow(mock, "completed", "normal")
	mock.ExpectQuery(`SELECT .* FROM "mission_business"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id"}))
	expectMulticaMissionMembers(mock, "owner")
	mock.ExpectQuery(`SELECT .* FROM "users"`).WillReturnRows(sqlmock.NewRows([]string{"id", "username"}).AddRow("owner", "经办人"))
	mock.ExpectCommit()
	changed, err := updater.UpdateStatus(context.Background(), "owner", "mission-1", "completed")
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMissionCallbackRejectsReadableParticipant(t *testing.T) {
	db, mock := newMulticaCredentialMockDB(t)
	updater := &missionMulticaStatusUpdater{ctx: &svc.ServiceContext{DefaultDB: db}}
	members := func() {
		mock.ExpectQuery(`SELECT .* FROM "mission_members"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id", "user_id", "member_type"}).AddRow("mission-1", "owner", "OWNER").AddRow("mission-1", "reader", "PARTICIPANT"))
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT .* FROM "missions".*FOR UPDATE`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "task_type"}).AddRow("mission-1", "pending", "normal"))
	expectMulticaMissionRow(mock, "pending", "normal")
	members()
	expectMulticaMissionRow(mock, "pending", "normal")
	mock.ExpectQuery(`SELECT .* FROM "mission_business"`).WillReturnRows(sqlmock.NewRows([]string{"mission_id"}))
	members()
	mock.ExpectQuery(`SELECT .* FROM "users"`).WillReturnRows(sqlmock.NewRows([]string{"id", "username"}).AddRow("owner", "经办人").AddRow("reader", "参与者"))
	mock.ExpectRollback()
	changed, err := updater.UpdateStatus(context.Background(), "reader", "mission-1", "completed")
	if changed || !errors.Is(err, ErrMissionPermissionDenied) {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
