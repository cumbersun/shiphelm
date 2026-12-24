package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

type agentWorkItemRoleStub struct {
	systemAdmin   bool
	spaceAdmins   map[string]bool
	checkedUserID string
	checkedSpace  string
}

func (s *agentWorkItemRoleStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return s.systemAdmin, nil
}

func (s *agentWorkItemRoleStub) IsSpaceOwner(context.Context, string, string) (bool, error) {
	return false, nil
}

func (s *agentWorkItemRoleStub) IsSpaceAdmin(_ context.Context, userID, spaceID string) (bool, error) {
	s.checkedUserID = userID
	s.checkedSpace = spaceID
	return s.spaceAdmins[spaceID], nil
}

func (s *agentWorkItemRoleStub) ListSpaceAdminSpaceIDs(context.Context, string) ([]string, error) {
	return nil, nil
}

func TestDecodeAgentWorkItemCreateArgumentsValidatesAndNormalizes(t *testing.T) {
	const assigneeID = "aaaaaaaa-0000-4000-8000-000000000001"
	const rawAssigneeID = "AAAAAAAA-0000-4000-8000-000000000001"
	raw := json.RawMessage(`{
		"requirement_id":" req-1 ","node_id":" node-1 ","title":" Work item ",
		"description":" Description ","priority":"P1","assignee_user_id":" ` + rawAssigneeID + ` ",
		"planned_start_at":"2026-07-15","planned_end_at":"2026-07-16",
		"estimate_days":1.5
	}`)
	got, err := decodeAgentWorkItemCreateArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.RequirementID != "req-1" || got.NodeID != "node-1" || got.Title != "Work item" || got.AssigneeUserID != assigneeID {
		t.Fatalf("got=%+v", got)
	}
	for _, invalid := range []json.RawMessage{
		json.RawMessage(`{"requirementId":"req-1","node_id":"node-1","title":"T","assignee_user_id":"u1"}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T","assignee_user_id":"` + assigneeID + `","priority":"p1"}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T","assignee_user_id":"` + assigneeID + `","estimate_days":0}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T","assignee_user_id":"` + assigneeID + `","planned_start_at":"2026-07-17","planned_end_at":"2026-07-16"}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T","assignee_user_id":"` + assigneeID + `","planned_start_at":"2026-07-15T00:00:00Z"}`),
	} {
		if _, err := decodeAgentWorkItemCreateArguments(invalid); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("raw=%s err=%v", invalid, err)
		}
	}
}

func TestDecodeAgentWorkItemCreateArgumentsPriorityDefaultsToP2(t *testing.T) {
	raw := json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T"}`)
	got, err := decodeAgentWorkItemCreateArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if got.Priority != agentDefaultWorkItemPriority {
		t.Fatalf("default priority=%q, want %q", got.Priority, agentDefaultWorkItemPriority)
	}

	explicit := json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","title":"T","priority":"P0"}`)
	gotExplicit, err := decodeAgentWorkItemCreateArguments(explicit)
	if err != nil {
		t.Fatal(err)
	}
	if gotExplicit.Priority != "P0" {
		t.Fatalf("explicit priority overwritten: %q", gotExplicit.Priority)
	}
}

func TestDecodeAgentWorkItemUpdateRequiresStrictNonEmptyPatch(t *testing.T) {
	valid := json.RawMessage(`{"work_item_id":"work-1","patch":{"status":"in_progress","priority":"P0","assignee_user_id":"AAAAAAAA-0000-4000-8000-000000000002"}}`)
	got, err := decodeAgentWorkItemUpdateArguments(valid)
	if err != nil || got.WorkItemID != "work-1" || got.Patch.Status == nil || *got.Patch.Status != "in_progress" ||
		got.Patch.AssigneeUserID == nil || *got.Patch.AssigneeUserID != "aaaaaaaa-0000-4000-8000-000000000002" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	for _, invalid := range []json.RawMessage{
		json.RawMessage(`{"work_item_id":"work-1","patch":{}}`),
		json.RawMessage(`{"work_item_id":"work-1","patch":{"status":"doing"}}`),
		json.RawMessage(`{"work_item_id":"work-1","patch":{"due_at":"2026-07-15"}}`),
		json.RawMessage(`{"workItemId":"work-1","patch":{"status":"in_progress"}}`),
		json.RawMessage(`{"work_item_id":"work-1","patch":{"assignee_user_id":"not-a-uuid"}}`),
	} {
		if _, err := decodeAgentWorkItemUpdateArguments(invalid); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("raw=%s err=%v", invalid, err)
		}
	}
}

func TestDecodeAgentWorkItemDeleteRequiresOnlyStableTargetField(t *testing.T) {
	got, err := decodeAgentWorkItemDeleteArguments(json.RawMessage(`{"work_item_id":" work-1 "}`))
	if err != nil || got.WorkItemID != "work-1" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	for _, invalid := range []json.RawMessage{
		json.RawMessage(`{}`),
		json.RawMessage(`{"work_item_id":" "}`),
		json.RawMessage(`{"workItemId":"work-1"}`),
		json.RawMessage(`{"work_item_id":"work-1","force":true}`),
	} {
		if _, err := decodeAgentWorkItemDeleteArguments(invalid); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("raw=%s err=%v", invalid, err)
		}
	}
}

func TestMergeAgentWorkItemFieldsPreservesUnrelatedExtra(t *testing.T) {
	description, priority := "new description", "P0"
	got, err := mergeAgentWorkItemFields(`{"integration":{"source":"lark"},"agent_fields":{"legacy":"keep","priority":"P2"}}`, &description, &priority)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decoded["integration"], map[string]any{"source": "lark"}) {
		t.Fatalf("unrelated extra lost: %s", got)
	}
	agentFields, ok := decoded["agent_fields"].(map[string]any)
	if !ok || agentFields["legacy"] != "keep" || agentFields["description"] != "new description" || agentFields["priority"] != "P0" {
		t.Fatalf("agent fields=%#v", decoded["agent_fields"])
	}
}

func TestMergeAgentWorkItemFieldsOnlyWritesPresentPatchAndPreservesNumbers(t *testing.T) {
	priority := "P0"
	got, err := mergeAgentWorkItemFields(`{"large_id":9007199254740993,"agent_fields":{"legacy":7,"description":"keep me"}}`, nil, &priority)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(got), &root); err != nil {
		t.Fatal(err)
	}
	if string(root["large_id"]) != "9007199254740993" {
		t.Fatalf("large number changed: %s", got)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(root["agent_fields"], &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["description"]) != `"keep me"` || string(fields["priority"]) != `"P0"` || string(fields["legacy"]) != "7" {
		t.Fatalf("fields=%s", root["agent_fields"])
	}

	description := "new"
	got, err = mergeAgentWorkItemFields(`{"agent_fields":{"priority":"P3"}}`, &description, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, `"priority":"P3"`) || !strings.Contains(got, `"description":"new"`) {
		t.Fatalf("got=%s", got)
	}

	got, err = mergeAgentWorkItemFields(`{"agent_fields":{"description":42}}`, nil, &priority)
	if err != nil {
		t.Fatal(err)
	}
	if fields := agentWorkItemFieldsFromExtra(got); fields.Priority != "P0" {
		t.Fatalf("independent field decode failed: %s fields=%+v", got, fields)
	}
	if !strings.Contains(got, `"description":42`) {
		t.Fatalf("non-string existing field was not preserved: %s", got)
	}
}

func TestAgentWorkItemCreateDoesNotAddRequirementStatusRestriction(t *testing.T) {
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	executeLogic, executeMock, closeExecute := newAgentNodeSQLTestLogic(t)
	defer closeExecute()
	expectAgentNodeRequirementLockStatus(executeMock, now, "completed")
	executeMock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	executeMock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "INACTIVE", now))
	err := executeLogic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1"})
	if err != nil {
		t.Fatalf("execute err=%v", err)
	}
	if err := executeMock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemCreateDoesNotAddNodeStatusRestriction(t *testing.T) {
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentNodeRequirementLockStatus(mock, now, "ACTIVE")
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "DONE", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "ACTIVE", now))

	err := logic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{
		RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1",
	})
	if err != nil {
		t.Fatalf("execute err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemPatchEffectiveDatesRejectReversedRange(t *testing.T) {
	start := "2026-07-17T00:00:00Z"
	end := "2026-07-16T00:00:00Z"
	patch := types.AgentWorkItemPatch{PlannedStartAt: &start, PlannedEndAt: &end}
	if err := validateAgentWorkItemPatchAgainstDates(patch, time.Time{}, time.Time{}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestAgentWorkItemStatusPermissionAllowsCurrentAssignee(t *testing.T) {
	const assigneeID = "00000000-0000-4000-8000-000000000086"
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, assigneeID)
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{})

	err := logic.ensureAgentWorkItemStatusUpdatePermission(&model.WorkItems{
		AssigneeUserId: sql.NullString{String: assigneeID, Valid: true},
	}, &model.Requirements{})
	if err != nil {
		t.Fatalf("assignee permission err=%v", err)
	}
}

func TestAgentWorkItemStatusPermissionAllowsSystemAdmin(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "system-admin")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := NewAgentMCPLogic(ctx, &svc.ServiceContext{})

	if err := logic.ensureAgentWorkItemStatusUpdatePermission(&model.WorkItems{}, &model.Requirements{}); err != nil {
		t.Fatalf("system admin permission err=%v", err)
	}
}

func TestAgentWorkItemStatusPermissionUsesExactTargetSpace(t *testing.T) {
	for _, test := range []struct {
		name       string
		adminSpace string
		wantErr    error
	}{
		{name: "target space admin allowed", adminSpace: "space-1"},
		{name: "different space admin denied", adminSpace: "space-other", wantErr: ErrAgentWorkItemStatusPermissionDenied},
		{name: "ordinary user denied", wantErr: ErrAgentWorkItemStatusPermissionDenied},
	} {
		t.Run(test.name, func(t *testing.T) {
			logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
			defer closeDB()
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
			logic.ctx = ctx
			logic.lifecycle.ctx = ctx
			roleStub := &agentWorkItemRoleStub{spaceAdmins: map[string]bool{test.adminSpace: true}}
			logic.svcCtx.RoleAssignmentsModel = roleStub
			logic.lifecycle.svcCtx.RoleAssignmentsModel = roleStub
			mock.ExpectQuery(`select space_id from "public"\."projects" where id = \$1 and deleted_at is null`).
				WithArgs("project-1").
				WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-1"))

			err := logic.ensureAgentWorkItemStatusUpdatePermission(
				&model.WorkItems{AssigneeUserId: sql.NullString{String: "other-user", Valid: true}},
				&model.Requirements{ProjectId: sql.NullString{String: "project-1", Valid: true}},
			)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("err=%v want=%v", err, test.wantErr)
			}
			if roleStub.checkedUserID != "actor-1" || roleStub.checkedSpace != "space-1" {
				t.Fatalf("checked user=%q space=%q", roleStub.checkedUserID, roleStub.checkedSpace)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentWorkItemStatusPermissionErrorUsesAgent403Contract(t *testing.T) {
	classification := ClassifyAgentMCPError(ErrAgentWorkItemStatusPermissionDenied)
	if classification.Status != http.StatusForbidden || classification.Code != "PERMISSION_DENIED" {
		t.Fatalf("classification=%+v", classification)
	}
}

func TestAgentWorkItemReadUsesAgentPriorityFromExtra(t *testing.T) {
	item := mapAgentWorkItemSearchItem(agentWorkItemCandidate{
		row:          &model.WorkItems{Id: "work-1", Extra: `{"agent_fields":{"priority":"P0","description":"secret details"}}`},
		requirement:  &model.Requirements{Id: "req-1", Priority: "P3"},
		assigneeName: "Tyler-BE-WEB3",
	})
	if item.Priority != "P0" {
		t.Fatalf("priority=%s", item.Priority)
	}
	if item.AssigneeName != "Tyler-BE-WEB3" {
		t.Fatalf("assignee_name=%s", item.AssigneeName)
	}
}

func TestAgentWorkItemChangeRecordsIgnoreEqualPointerValues(t *testing.T) {
	value1 := "2026-07-15T00:00:00Z"
	value2 := "2026-07-15T00:00:00Z"
	changes := agentWorkItemChangeRecords(
		map[string]any{"planned_start_at": &value1, "title": "Before"},
		map[string]any{"planned_start_at": &value2, "title": "After"},
	)
	if len(changes) != 1 || changes[0].Field != "title" {
		t.Fatalf("changes=%+v", changes)
	}
}

func TestAgentWorkItemCreateValidatesLockedStateBeforeInsert(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLock(mock, now)
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "ACTIVE", now))

	err := logic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{
		RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemExecutionAllowsExistingInactiveAssignee(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 123, time.UTC)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "INACTIVE", now))

	err := logic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{
		RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemExecutionClassifiesMissingAssigneeAsValidation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 123, time.UTC)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRows(now, "ACTIVE"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}))

	err := logic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{
		RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1",
	})
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "assignee users do not exist") {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemExecutionAllowsNonProjectMemberAssignee(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 123, time.UTC)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).
		WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "ACTIVE", now))
	err := logic.prepareAgentWorkItemCreateExecution(types.AgentWorkItemCreateArguments{
		RequirementID: "req-1", NodeID: "node-1", Title: "T", Priority: "P1", AssigneeUserID: "user-1",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemScheduleUpdateDoesNotRevalidateExistingAssignee(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	assigneeID := "00000000-0000-4000-8000-000000000086"
	expectAgentWorkItemGormLookup(mock, now, assigneeID, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	expectAgentWorkItemGormLookup(mock, now, assigneeID, true)

	plannedEndAt := "2026-07-23"
	_, err := logic.prepareAgentWorkItemUpdateExecution(types.AgentWorkItemUpdateArguments{
		WorkItemID: "work-1",
		Patch:      types.AgentWorkItemPatch{PlannedEndAt: &plannedEndAt},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemUpdateAllowsDirectCompletionOnClosedNode(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	assigneeID := "00000000-0000-4000-8000-000000000086"
	expectAgentWorkItemGormLookup(mock, now, assigneeID, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "done", "role-1", now, `{}`))
	expectAgentWorkItemGormLookup(mock, now, assigneeID, true)

	completed := "completed"
	row, err := logic.prepareAgentWorkItemUpdateExecution(types.AgentWorkItemUpdateArguments{
		WorkItemID: "work-1",
		Patch:      types.AgentWorkItemPatch{Status: &completed},
	})
	if err != nil || row == nil || row.Status != "pending" {
		t.Fatalf("row=%+v err=%v", row, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteNodeRuntimeIfStatusOnlyTransitionWinnerSucceeds(t *testing.T) {
	for _, test := range []struct {
		name         string
		rowsAffected int64
		wantChanged  bool
	}{
		{name: "wins transition", rowsAffected: 1, wantChanged: true},
		{name: "loses concurrent transition", rowsAffected: 0, wantChanged: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
			defer closeDB()
			now := time.Date(2026, 8, 13, 11, 0, 0, 0, time.UTC)
			node := &model.RequirementNodes{
				Id: "node-1", Status: "done", CompletedAt: sql.NullTime{Time: now, Valid: true}, UpdatedAt: now,
			}
			mock.ExpectExec(`(?is)update requirement_nodes.*set status = \$1.*where id = \$6.*status = \$7`).
				WithArgs("done", nil, now, now, nil, "node-1", "active").
				WillReturnResult(sqlmock.NewResult(0, test.rowsAffected))

			changed, err := NewWorkItemService(context.Background(), logic.svcCtx).completeNodeRuntimeIfStatus(node, "active")
			if err != nil {
				t.Fatal(err)
			}
			if changed != test.wantChanged {
				t.Fatalf("changed=%v want=%v", changed, test.wantChanged)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentWorkItemUpdateRejectsOtherAssigneeStatusForDifferentSpaceAdmin(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	// This reproduces the risky middleware state: the actor is an administrator
	// somewhere, but the Agent route has not resolved the target work item's space.
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_space_admin": true})
	logic.ctx = ctx
	logic.lifecycle.ctx = ctx
	roleStub := &agentWorkItemRoleStub{spaceAdmins: map[string]bool{"space-other": true}}
	logic.svcCtx.RoleAssignmentsModel = roleStub

	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	assigneeID := "00000000-0000-4000-8000-000000000086"
	expectAgentWorkItemGormLookup(mock, now, assigneeID, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentWorkItemPermissionRequirementRows(now, "project-1"))
	// IsAdminFromCtx no longer treats a space admin as admin, so
	// ensureRequirementModifiableRow falls through to IsRequirementRelatedParty,
	// which re-fetches the requirement. Mark actor-1 as the creator so that
	// check short-circuits without needing to mock the participant/work-item
	// fallback queries too.
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentWorkItemRelatedPartyRequirementRows(now, "actor-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	expectAgentWorkItemGormLookup(mock, now, assigneeID, true)
	mock.ExpectQuery(`select space_id from "public"\."projects" where id = \$1 and deleted_at is null`).
		WithArgs("project-1").
		WillReturnRows(sqlmock.NewRows([]string{"space_id"}).AddRow("space-1"))

	completed := "completed"
	_, err := logic.prepareAgentWorkItemUpdateExecution(types.AgentWorkItemUpdateArguments{
		WorkItemID: "work-1",
		Patch:      types.AgentWorkItemPatch{Status: &completed},
	})
	if !errors.Is(err, ErrAgentWorkItemStatusPermissionDenied) {
		t.Fatalf("err=%v", err)
	}
	if roleStub.checkedUserID != "actor-1" || roleStub.checkedSpace != "space-1" {
		t.Fatalf("checked user=%q space=%q", roleStub.checkedUserID, roleStub.checkedSpace)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func agentWorkItemPermissionRequirementRows(now time.Time, projectID string) *sqlmock.Rows {
	columns := strings.Split("id,requirement_no,project_id,pm_user_id,proposer_user_id,title,description,priority,status,current_phase_code,current_visible_node_id,expected_release_at,released_date,released_at,fe_expected_release_date,app_expected_release_date,server_expected_release_date,started_at,completed_at,terminated_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,template_id,template_name_snapshot,template_version_snapshot,business_id,lead_business_id,is_urgent,requires_translation,requirement_type,source_type,proposed_at,parent_requirement_id,terminate_reason,iteration_id,summary,info_review_client_types,info_review_complexity,info_review_requirement_type,info_review_sites", ",")
	values := make([]driver.Value, len(columns))
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = "req-1"
		case "requirement_no":
			values[index] = "REQ-1"
		case "project_id":
			values[index] = projectID
		case "title", "description":
			values[index] = "value"
		case "priority":
			values[index] = "P1"
		case "status":
			values[index] = "ACTIVE"
		case "current_phase_code":
			values[index] = "START"
		case "created_at", "updated_at":
			values[index] = now
		case "extra":
			values[index] = "{}"
		case "is_urgent", "requires_translation":
			values[index] = false
		case "requirement_type", "source_type":
			values[index] = "PRODUCT"
		default:
			values[index] = nil
		}
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}

func agentWorkItemRelatedPartyRequirementRows(now time.Time, createdBy string) *sqlmock.Rows {
	columns := strings.Split("id,requirement_no,project_id,pm_user_id,proposer_user_id,title,description,priority,status,current_phase_code,current_visible_node_id,expected_release_at,released_date,released_at,fe_expected_release_date,app_expected_release_date,server_expected_release_date,started_at,completed_at,terminated_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,template_id,template_name_snapshot,template_version_snapshot,business_id,lead_business_id,is_urgent,requires_translation,requirement_type,source_type,proposed_at,parent_requirement_id,terminate_reason,iteration_id,summary,info_review_client_types,info_review_complexity,info_review_requirement_type,info_review_sites", ",")
	values := make([]driver.Value, len(columns))
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = "req-1"
		case "requirement_no":
			values[index] = "REQ-1"
		case "created_by":
			values[index] = createdBy
		case "title", "description":
			values[index] = "value"
		case "priority":
			values[index] = "P1"
		case "status":
			values[index] = "ACTIVE"
		case "current_phase_code":
			values[index] = "START"
		case "created_at", "updated_at":
			values[index] = now
		case "extra":
			values[index] = "{}"
		case "is_urgent", "requires_translation":
			values[index] = false
		case "requirement_type", "source_type":
			values[index] = "PRODUCT"
		default:
			values[index] = nil
		}
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}

func TestAgentWorkItemUpdateDoesNotRevalidateEquivalentAssignee(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	assigneeID := "a0b00000-0000-4000-8000-000000000086"
	expectAgentWorkItemGormLookup(mock, now, assigneeID, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	expectAgentWorkItemGormLookup(mock, now, assigneeID, true)

	equivalentAssigneeID := strings.ToUpper(assigneeID)
	_, err := logic.prepareAgentWorkItemUpdateExecution(types.AgentWorkItemUpdateArguments{
		WorkItemID: "work-1",
		Patch:      types.AgentWorkItemPatch{AssigneeUserID: &equivalentAssigneeID},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemUpdateAllowsChangedAssigneeOutsideProject(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	currentAssigneeID := "00000000-0000-4000-8000-000000000086"
	newAssigneeID := "00000000-0000-4000-8000-000000000087"
	expectAgentWorkItemGormLookup(mock, now, currentAssigneeID, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*limit \$2.*for update`).WithArgs("node-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).WithArgs(newAssigneeID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow(newAssigneeID, "ACTIVE", now))
	expectAgentWorkItemGormLookup(mock, now, currentAssigneeID, true)

	row, err := logic.prepareAgentWorkItemUpdateExecution(types.AgentWorkItemUpdateArguments{
		WorkItemID: "work-1",
		Patch:      types.AgentWorkItemPatch{AssigneeUserID: &newAssigneeID},
	})
	if err != nil || row == nil || row.Id != "work-1" {
		t.Fatalf("row=%+v err=%v", row, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemCreateCommitsCanonicalServiceWriteAndAudit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000084"
	assigneeID := "00000000-0000-4000-8000-000000000084"
	capturedID := ""
	mock.ExpectBegin()
	expectOwningRequirementMutable(mock, "req-1")
	expectAgentWorkItemUserLookup(mock, assigneeID)
	expectAgentWorkItemNodeLookup(mock)
	mock.ExpectExec(`(?i)insert into "public"\."work_items"`).WithArgs(
		agentCaptureStringMatcher{target: &capturedID}, "req-1", "node-1", nil, "requirement", "Created title", "Created description", assigneeID, "pending",
		nil, nil, nil, nil, nil, nil, "{}", nil, nil, nil, "delivery", nil, nil, nil,
	).WillReturnResult(sqlmock.NewResult(1, 1))
	expectAgentWorkItemNodeLookup(mock)
	// This audit fixture has no webhook repository. The canonical service still
	// synchronizes members and release projections inside the transaction.
	expectAgentWorkItemMemberSync(mock, assigneeID)
	expectRequirementReleasedDateSync(mock, "req-1")
	expectAgentWorkItemRuntimeUpdate(mock, agentSameStringMatcher{target: &capturedID}, "Created title", "Created description", assigneeID, "pending", agentWorkItemExtraMatcher{description: "Created description", priority: "P1"})
	mock.ExpectExec(`(?i)update "work_items" set "created_by"=\$1,"updated_by"=\$2 where id = \$3`).
		WithArgs("user-1", "user-1", agentSameStringMatcher{target: &capturedID}).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAgentWorkItemNumberLookup(mock, agentSameStringMatcher{target: &capturedID})
	expectAgentWorkItemActionAudit(mock, "succeeded", actionID, "AGENT_WORK_ITEM_CREATE", agentSameStringMatcher{target: &capturedID}, sqlmock.NewResult(1, 1), nil)
	mock.ExpectCommit()

	result, err := logic.withAgentActionTransaction(AgentAuditMeta{ActionID: actionID, Tool: "codrive.work_item.create", Intent: "work_item.create", ResourceType: "WORK_ITEM", ActionType: "AGENT_WORK_ITEM_CREATE"}, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.createAgentWorkItem(types.AgentWorkItemCreateArguments{RequirementID: "req-1", NodeID: "node-1", Title: "Created title", Description: "Created description", Priority: "P1", AssigneeUserID: assigneeID}, "user-1", actionID)
	})
	if err != nil {
		t.Fatal(err)
	}
	created := result.Result.(map[string]any)
	if capturedID == "" || created["id"] != capturedID || created["description"] != "Created description" || created["priority"] != "P1" || created["work_item_no"] != "WI-101" {
		t.Fatalf("captured=%q result=%#v", capturedID, created)
	}
	if len(result.ChangeRecords) != 1 || result.ChangeRecords[0].Field != "work_item.created" {
		t.Fatalf("changes=%+v", result.ChangeRecords)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemUpdateCommitsOnlyPatchedFieldsAndAudit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000085"
	assigneeID := "00000000-0000-4000-8000-000000000085"
	before := agentWorkItemTestRow("work-1", assigneeID)
	newTitle, newPriority := "Updated title", "P0"
	mock.ExpectBegin()
	expectAgentWorkItemNumberLookup(mock, "work-1")
	expectAgentWorkItemLookup(mock, before)
	expectAgentWorkItemRuntimeUpdate(mock, "work-1", newTitle, before.Description, assigneeID, "pending", agentWorkItemExtraMatcher{description: "keep description", priority: "P2"})
	expectAgentWorkItemNodeLookup(mock)
	expectAgentWorkItemMemberSync(mock, assigneeID)
	expectRequirementReleasedDateSync(mock, "req-1")
	expectAgentWorkItemRuntimeUpdate(mock, "work-1", newTitle, before.Description, assigneeID, "pending", agentWorkItemExtraMatcher{description: "keep description", priority: "P0", legacy: "keep"})
	expectAgentWorkItemNumberLookup(mock, "work-1")
	expectAgentWorkItemActionAudit(mock, "succeeded", actionID, "AGENT_WORK_ITEM_UPDATE", "work-1", sqlmock.NewResult(1, 1), nil)
	mock.ExpectCommit()

	result, err := logic.withAgentActionTransaction(testAgentWorkItemAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.updateAgentWorkItem(before, types.AgentWorkItemPatch{Title: &newTitle, Priority: &newPriority}, "user-1", actionID)
	})
	if err != nil {
		t.Fatal(err)
	}
	updated := result.Result.(map[string]any)
	if updated["title"] != newTitle || updated["priority"] != "P0" || updated["description"] != "keep description" || updated["work_item_no"] != "WI-101" {
		t.Fatalf("result=%#v", updated)
	}
	fields := make([]string, 0, len(result.ChangeRecords))
	for _, change := range result.ChangeRecords {
		fields = append(fields, change.Field)
	}
	if !reflect.DeepEqual(fields, []string{"priority", "title"}) {
		t.Fatalf("changes=%+v", result.ChangeRecords)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentWorkItemAuditFailureRollsBackBusinessWriteAndDropsAfterCommit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000083"
	auditErr := errors.New("audit insert failed")
	mock.ExpectBegin()
	assigneeID := "00000000-0000-4000-8000-000000000083"
	before := agentWorkItemTestRow("work-1", assigneeID)
	newTitle := "Updated"
	expectAgentWorkItemNumberLookup(mock, "work-1")
	expectAgentWorkItemLookup(mock, before)
	expectAgentWorkItemRuntimeUpdate(mock, "work-1", newTitle, before.Description, assigneeID, "pending", agentWorkItemExtraMatcher{description: "keep description", priority: "P2"})
	expectAgentWorkItemNodeLookup(mock)
	expectAgentWorkItemMemberSync(mock, assigneeID)
	expectRequirementReleasedDateSync(mock, "req-1")
	expectAgentWorkItemRuntimeUpdate(mock, "work-1", newTitle, before.Description, assigneeID, "pending", agentWorkItemExtraMatcher{description: "keep description", priority: "P2"})
	expectAgentWorkItemNumberLookup(mock, "work-1")
	expectAgentWorkItemAuditInsert(mock, "succeeded", actionID, nil, auditErr)
	mock.ExpectRollback()
	expectAgentWorkItemAuditInsert(mock, "failed", actionID, sqlmock.NewResult(1, 1), nil)

	queuedCallbacks := 0
	_, err := logic.withAgentActionTransaction(testAgentWorkItemAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		result, updateErr := tx.updateAgentWorkItem(before, types.AgentWorkItemPatch{Title: &newTitle}, "user-1", actionID)
		if updateErr != nil {
			return nil, updateErr
		}
		if tx.lifecycle.afterCommit == nil || len(*tx.lifecycle.afterCommit) != 1 {
			t.Fatalf("actual WorkItemService callback queue=%v", tx.lifecycle.afterCommit)
		}
		*tx.lifecycle.afterCommit = append(*tx.lifecycle.afterCommit, func(*LifecycleAPILogic) { queuedCallbacks++ })
		return result, nil
	})
	if !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("err=%v", err)
	}
	if queuedCallbacks != 0 {
		t.Fatalf("after-commit callback ran despite rollback: %d", queuedCallbacks)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type agentCaptureStringMatcher struct{ target *string }

func (m agentCaptureStringMatcher) Match(value driver.Value) bool {
	text, ok := value.(string)
	if !ok || text == "" || m.target == nil {
		return false
	}
	*m.target = text
	return true
}

type agentSameStringMatcher struct{ target *string }

func (m agentSameStringMatcher) Match(value driver.Value) bool {
	text, ok := value.(string)
	return ok && m.target != nil && *m.target != "" && text == *m.target
}

type agentWorkItemExtraMatcher struct {
	description string
	priority    string
	legacy      string
}

func (m agentWorkItemExtraMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	fields := agentWorkItemFieldsFromExtra(raw)
	if fields.Description != m.description || fields.Priority != m.priority {
		return false
	}
	if m.legacy == "" {
		return true
	}
	var root map[string]json.RawMessage
	var agentFields map[string]json.RawMessage
	return json.Unmarshal([]byte(raw), &root) == nil && json.Unmarshal(root["agent_fields"], &agentFields) == nil && string(agentFields["legacy"]) == `"`+m.legacy+`"`
}

func agentWorkItemTestRow(id, assigneeID string) *model.WorkItems {
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	return &model.WorkItems{Id: id, RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement", Title: "Before title", Description: "keep description", AssigneeUserId: sql.NullString{String: assigneeID, Valid: true}, Status: "pending", Extra: `{"agent_fields":{"description":"keep description","priority":"P2","legacy":"keep"}}`, CreatedAt: now, UpdatedAt: now}
}

func expectAgentWorkItemUserLookup(mock sqlmock.Sqlmock, userID string) {
	expectAgentWorkItemUserLookupStatus(mock, userID, "ACTIVE", time.Now())
}

func expectAgentWorkItemUserLookupStatus(mock sqlmock.Sqlmock, userID, status string, now time.Time) {
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id = \$1 limit 1`).WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_key", "username", "avatar_url", "department", "status", "last_login_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra"}).
			AddRow(userID, "assignee", "Assignee", nil, nil, status, nil, now, now, nil, nil, nil, `{}`))
}

func expectAgentWorkItemNodeLookup(mock sqlmock.Sqlmock) {
	expectAgentWorkItemNodeLookupStatus(mock, "PENDING")
}

func expectAgentWorkItemNodeLookupStatus(mock sqlmock.Sqlmock, status string) {
	columns := strings.Split("id,requirement_id,requirement_phase_id,role_id,assignee_user_id,skill_id,node_code,title,description,node_type,status,sort_order,can_skip,skip_task_generation,prompt_template,input_context,output_summary,planned_start_at,planned_end_at,estimate_days,started_at,completed_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,rollback_mark_type,default_task_rules", ",")
	values := make([]driver.Value, len(columns))
	now := time.Now()
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = "node-1"
		case "requirement_id":
			values[index] = "req-1"
		case "requirement_phase_id":
			values[index] = "phase-1"
		case "role_id":
			values[index] = "role-1"
		case "node_code":
			values[index] = "NODE"
		case "title":
			values[index] = "Node"
		case "node_type":
			values[index] = "TASK"
		case "status":
			values[index] = status
		case "sort_order":
			values[index] = int64(1)
		case "can_skip":
			values[index] = false
		case "skip_task_generation":
			values[index] = false
		case "input_context", "output_summary", "extra":
			values[index] = `{}`
		case "created_at", "updated_at":
			values[index] = now
		default:
			values[index] = nil
		}
	}
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_nodes" where id = \$1 limit 1`).WithArgs("node-1").
		WillReturnRows(sqlmock.NewRows(columns).AddRow(values...))
}

// Model the canonical member synchronization for a task whose PD already
// participates in the requirement. Both reads and the extra write remain real
// service calls; only the database boundary is mocked.
func expectAgentWorkItemMemberSync(mock sqlmock.Sqlmock, assigneeID string) {
	const roleID = "00000000-0000-4000-8000-000000000099"
	expectOwningRequirementMutable(mock, "req-1")
	mock.ExpectQuery(`(?is)SELECT wi.assignee_user_id as user_id, rn.node_code, r.role_key.*FROM work_items wi`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"user_id", "node_code", "role_key"}).AddRow(assigneeID, "NODE", "PD"))
	mock.ExpectQuery(`(?is)SELECT DISTINCT upper\(trim\(r.role_key\)\).*FROM requirement_nodes rn`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"role_key"}))
	mock.ExpectQuery(`(?is)SELECT upper\(trim\(r\.role_key\)\) AS role_key, rn\.skip_task_generation\s+FROM requirement_nodes rn`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"role_key", "skip_task_generation"}).AddRow("PD", false))
	expectOwningRequirementMutable(mock, "req-1")
	mock.ExpectQuery(`(?is)SELECT rp.user_id,r.role_key,rp.member_type FROM requirement_participants rp`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"user_id", "role_key", "member_type"}).AddRow(assigneeID, "PD", "PARTICIPANT"))
	mock.ExpectExec(`(?is)UPDATE requirements SET extra = \$1, updated_at = \$2 WHERE id = \$3`).
		WithArgs(agentWorkItemMembersMatcher{userID: assigneeID}, sqlmock.AnyArg(), "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)SELECT id, user_id, role_id, coalesce\(member_type, 'PARTICIPANT'\) as member_type, deleted_at FROM requirement_participants`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "role_id", "member_type", "deleted_at"}).AddRow("participant-1", assigneeID, roleID, "PARTICIPANT", nil))
	mock.ExpectQuery(`SELECT id FROM roles WHERE role_key = \$1 AND deleted_at IS NULL LIMIT 1`).
		WithArgs("PD").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(roleID))
}

type agentWorkItemMembersMatcher struct{ userID string }

func (m agentWorkItemMembersMatcher) Match(value driver.Value) bool {
	var extra lifecycleRequirementExtra
	text, ok := value.(string)
	if !ok {
		return false
	}
	if _, err := parseExtraBucket(text, &extra); err != nil {
		return false
	}
	return len(extra.Members) == 1 && extra.Members[0].RoleKey == "PD" &&
		extra.Members[0].MemberType == "PARTICIPANT" && reflect.DeepEqual(extra.Members[0].Users, []string{m.userID})
}

func expectAgentWorkItemNumberLookup(mock sqlmock.Sqlmock, id any) {
	mock.ExpectQuery(`(?is)SELECT COALESCE\(work_item_no, ''\) FROM "work_items" WHERE id = \$1 LIMIT \$2`).
		WithArgs(id, 1).WillReturnRows(sqlmock.NewRows([]string{"work_item_no"}).AddRow("WI-101"))
}

func expectRequirementReleasedDateSync(mock sqlmock.Sqlmock, requirementID string) {
	mock.ExpectExec(`(?is)update "public"\."requirements"\s+set released_date = agg.released_date`).
		WithArgs(requirementID, "需求发布", "生产发布").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectRequirementReleasedAtSyncNoWrite(mock sqlmock.Sqlmock, requirementID string) {
	mock.ExpectQuery(`(?is)select\s+count\(\*\) as total`).
		WithArgs(requirementID, "需求发布", "生产发布").
		WillReturnRows(sqlmock.NewRows([]string{"total", "incomplete"}).AddRow(0, 0))
}

func expectAgentWorkItemLookup(mock sqlmock.Sqlmock, row *model.WorkItems) {
	columns := strings.Split("id,requirement_id,requirement_node_id,source_work_item_id,work_item_type,title,description,assignee_user_id,status,release_tag,planned_start_at,planned_end_at,estimate_days,started_at,completed_at,extra,created_at,updated_at,created_by,updated_by,deleted_at,task_kind,task_sub_type,review_result,source_task_rule_key", ",")
	releaseTag := interface{}(nil)
	if row.ReleaseTag.Valid {
		releaseTag = row.ReleaseTag.String
	}
	mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id = \$1 limit 1`).WithArgs(row.Id).
		WillReturnRows(sqlmock.NewRows(columns).AddRow(row.Id, row.RequirementId, row.RequirementNodeId, nil, row.WorkItemType, row.Title, row.Description, row.AssigneeUserId.String, row.Status, releaseTag, nil, nil, nil, nil, nil, row.Extra, row.CreatedAt, row.UpdatedAt, nil, nil, nil, nil, nil, nil, nil))
	expectOwningRequirementMutable(mock, row.RequirementId)
}

func expectOwningRequirementMutable(mock sqlmock.Sqlmock, requirementID string) {
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs(requirementID).WillReturnRows(agentTestRequirementRows(now, "ACTIVE"))
}

func expectAgentWorkItemGormLookup(mock sqlmock.Sqlmock, now time.Time, assigneeID string, forUpdate bool) {
	pattern := `(?is)select \* from "work_items".*id = \$1.*limit \$2`
	if forUpdate {
		pattern += `.*for update`
	}
	mock.ExpectQuery(pattern).WithArgs("work-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "work_item_type", "title", "description", "assignee_user_id", "status", "updated_at", "extra"}).
			AddRow("work-1", "req-1", "node-1", "requirement", "Title", "", assigneeID, "pending", now, `{"agent_fields":{"priority":"P2"}}`))
}

func expectAgentWorkItemRuntimeUpdate(mock sqlmock.Sqlmock, id any, title, description, assigneeID, status string, extra driver.Value) {
	mock.ExpectExec(`(?i)update "public"\."work_items" set title = \$2.*where id = \$1`).WithArgs(
		id, title, description, assigneeID, status, sqlmock.AnyArg(), nil, nil, nil, nil, nil, extra, sqlmock.AnyArg(), sqlmock.AnyArg(), nil,
	).WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectAgentWorkItemActionAudit(mock sqlmock.Sqlmock, status, actionID, actionType string, resourceID any, result driver.Result, insertErr error) {
	if status != "succeeded" {
		mock.ExpectQuery(`(?is)SELECT "requirement_id" FROM "work_items" WHERE id = \$1 AND deleted_at IS NULL LIMIT \$2`).WithArgs(resourceID, 1).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-1"))
	}
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	expectation := mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs("WORK_ITEM", resourceID, actionType, "user-1", nil, nil, "{}", agentAuditContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg())
	if insertErr != nil {
		expectation.WillReturnError(insertErr)
		return
	}
	expectation.WillReturnResult(result)
	if status != "succeeded" {
		return
	}
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", agentRequirementChangeProjectionAction, "user-1", nil, nil, "{}",
		agentRequirementProjectionContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
}

func TestAgentTransactionWorkItemServiceQueuesWebhookForAfterCommit(t *testing.T) {
	callbacks := []func(*LifecycleAPILogic){}
	logic := &AgentMCPLogic{
		lifecycle: &LifecycleAPILogic{afterCommit: &callbacks},
		svcCtx:    &svc.ServiceContext{},
	}
	service := newAgentTransactionWorkItemService(logic)
	service.publishWorkItemWebhookEvent(&model.WorkItems{Id: "work-1"}, workItemWebhookContext{EventType: "work_item.updated"})
	if len(callbacks) != 1 {
		t.Fatalf("callbacks=%d", len(callbacks))
	}
}

type reopenedRequirementRecorder struct {
	model.RequirementsModel
	extras []string
}

func (r *reopenedRequirementRecorder) Update(ctx context.Context, row *model.Requirements) error {
	r.extras = append(r.extras, row.Extra)
	return r.RequirementsModel.Update(ctx, row)
}

type reopenedCardMatcher struct{}

func (reopenedCardMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(raw, &extra); err != nil {
		return false
	}
	card, ok := extra.Cards["P1"]
	return ok && card.Status == types.LifecycleCardStatusPending && !card.RunCompleted
}

func TestWorkItemPatchPreservesCanonicalDoneNodeReopen(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	recorder := &reopenedRequirementRecorder{RequirementsModel: logic.svcCtx.RequirementsModel}
	logic.svcCtx.RequirementsModel = recorder
	now := time.Date(2026, 7, 14, 16, 0, 0, 0, time.UTC)
	workItem := &model.WorkItems{
		Id: "work-1", RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement",
		Title: "Done work", AssigneeUserId: sql.NullString{String: "00000000-0000-4000-8000-000000000083", Valid: true},
		Status: "completed", Extra: `{}`, CreatedAt: now, UpdatedAt: now,
	}
	expectAgentWorkItemLookup(mock, workItem)
	mock.ExpectQuery(`(?is)SELECT status,COALESCE\(workflow_publication_id::text,''\) AS publication_id FROM work_items WHERE id=\$1 FOR UPDATE`).
		WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"status", "publication_id"}).AddRow("completed", ""))
	mock.ExpectQuery(`(?is)select status from requirements where id = \(select requirement_id::uuid from work_items where id = \$1\)`).
		WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"status"}).AddRow("ACTIVE"))
	mock.ExpectExec(`(?is)update "public"\."work_items" set title = \$2.*where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAgentWorkItemNodeLookup(mock)
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."work_items" wi where wi.requirement_node_id = \$1.*status <> 'completed'`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	// d5464d0d9「节点下无任务时不联动」新增的总数守卫：节点下还有任务（总数=1）才继续联动节点状态。
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."work_items" wi where wi\.deleted_at is null and \(wi\.work_item_type = 'bug' OR EXISTS \(SELECT 1 FROM requirements owner_req WHERE owner_req\.id::text = wi\.requirement_id AND owner_req\.deleted_at IS NULL\)\) and wi\.requirement_node_id = \$1 and wi\.work_item_type <> \$2$`).
		WithArgs("node-1", "review").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_nodes" where id = \$1 limit 1`).
		WithArgs("node-1").WillReturnRows(agentTestNodeRows(now, "node-1", "phase-1", "P1", "done"))
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."work_items" wi where wi.deleted_at is null.*wi.requirement_node_id = \$1.*wi.work_item_type <> \$2.*wi.status = \$3`).
		WithArgs("node-1", "review", "in_progress").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`(?is)update "public"\."requirement_nodes" set assignee_user_id = \$2.*where id = \$1`).
		WithArgs("node-1", sqlmock.AnyArg(), sqlmock.AnyArg(), "pending", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), nil, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	requirementExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"done","runCompleted":true}}}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectExec(`(?is)update "public"\."requirements" set .*updated_at = now\(\) where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))

	// Current projection and membership dependencies remain active on the
	// canonical patch path. This node has no active role, so the joins yield
	// no linked users; the pending card state must still survive both writes.
	mock.ExpectQuery(`(?is)SELECT extra, current_visible_node_id FROM requirements WHERE id = \$1 AND deleted_at IS NULL`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"extra", "current_visible_node_id"}).AddRow(requirementExtra, nil))
	mock.ExpectQuery(`(?is)SELECT rn.id as node_id.*FROM requirement_nodes rn`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"node_id", "node_code", "status", "role_key", "phase_order", "sort_order"}))
	mock.ExpectQuery(`(?is)SELECT DISTINCT wi.requirement_node_id.*FROM work_items wi`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"requirement_node_id"}))
	mock.ExpectExec(`(?is)UPDATE requirements SET current_visible_node_id = \$1, updated_at = NOW\(\) WHERE id = \$2`).WithArgs(nil, "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	pendingExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"pending","runCompleted":false}}}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", pendingExtra))
	mock.ExpectQuery(`(?is)SELECT wi.assignee_user_id as user_id, rn.node_code, r.role_key.*FROM work_items wi`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"user_id", "node_code", "role_key"}))
	mock.ExpectQuery(`(?is)SELECT DISTINCT upper\(trim\(r.role_key\)\) FROM requirement_nodes rn`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"role_key"}))
	mock.ExpectQuery(`(?is)SELECT upper\(trim\(r\.role_key\)\) AS role_key, rn\.skip_task_generation\s+FROM requirement_nodes rn`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"role_key", "skip_task_generation"}))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", pendingExtra))
	mock.ExpectQuery(`(?is)SELECT rp.user_id,r.role_key,rp.member_type FROM requirement_participants rp`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"user_id", "role_key", "member_type"}))
	mock.ExpectExec(`(?is)UPDATE requirements SET extra = \$1, updated_at = \$2 WHERE id = \$3`).WithArgs(reopenedCardMatcher{}, sqlmock.AnyArg(), "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)SELECT id, user_id, role_id, coalesce\(member_type, 'PARTICIPANT'\) as member_type, deleted_at FROM requirement_participants WHERE requirement_id = \$1`).WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "role_id", "member_type", "deleted_at"}))

	expectRequirementReleasedDateSync(mock, "req-1")
	expectRequirementReleasedAtSyncNoWrite(mock, "req-1")

	service := NewWorkItemService(logic.ctx, logic.svcCtx)
	next := "pending"
	updated, err := service.patchRow("work-1", &types.PatchWorkItemRequest{Status: &next})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "pending" {
		t.Fatalf("updated=%+v", updated)
	}
	if len(recorder.extras) != 1 || !(reopenedCardMatcher{}).Match(recorder.extras[0]) {
		t.Fatalf("card reopening not persisted: %v", recorder.extras)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkItemCreateAllowsCompletedRequirementNode(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	assigneeID := "00000000-0000-4000-8000-000000000084"
	capturedID := ""
	expectOwningRequirementMutable(mock, "req-1")
	expectAgentWorkItemUserLookup(mock, assigneeID)
	expectAgentWorkItemNodeLookupStatus(mock, "DONE")
	mock.ExpectExec(`(?i)insert into "public"\."work_items"`).WithArgs(
		agentCaptureStringMatcher{target: &capturedID}, "req-1", "node-1", nil, "requirement", "Child task", "", assigneeID, "pending",
		nil, nil, nil, nil, nil, nil, "{}", nil, nil, nil, "delivery", nil, nil, nil,
	).WillReturnResult(sqlmock.NewResult(1, 1))
	expectAgentWorkItemNodeLookupStatus(mock, "DONE")
	expectRequirementReleasedDateSync(mock, "req-1")

	svcCtx := *logic.svcCtx
	svcCtx.DefaultDB = nil
	svcCtx.WebhookRepo = nil
	callbacks := []func(*LifecycleAPILogic){}
	service := NewWorkItemService(logic.ctx, &svcCtx)
	service.afterCommit = &callbacks
	row, _, err := service.createRow(&types.CreateWorkItemRequest{
		RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement",
		Title: "Child task", AssigneeUserId: assigneeID, Status: "pending",
	}, true)
	if err != nil {
		t.Fatalf("create on completed node: %v", err)
	}
	if capturedID == "" || row.Id != capturedID {
		t.Fatalf("captured=%q row=%+v", capturedID, row)
	}
	if !row.TaskKind.Valid || row.TaskKind.String != "delivery" {
		t.Fatalf("manual requirement task kind=%+v, want delivery", row.TaskKind)
	}
	if len(callbacks) != 1 {
		t.Fatalf("callbacks=%d", len(callbacks))
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func testAgentWorkItemAuditMeta(actionID string) AgentAuditMeta {
	return AgentAuditMeta{ActionID: actionID, Tool: "codrive.work_item.update", Intent: "work_item.update", ResourceType: "WORK_ITEM", ResourceID: "work-1", ActionType: "AGENT_WORK_ITEM_UPDATE", SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator"}
}

func expectAgentWorkItemAuditInsert(mock sqlmock.Sqlmock, status, actionID string, result driver.Result, insertErr error) {
	if status != "succeeded" {
		mock.ExpectQuery(`(?is)SELECT "requirement_id" FROM "work_items" WHERE id = \$1 AND deleted_at IS NULL LIMIT \$2`).WithArgs("work-1", 1).WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-1"))
	}
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	expectation := mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs("WORK_ITEM", "work-1", "AGENT_WORK_ITEM_UPDATE", "user-1", nil, nil, "{}", agentAuditContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg())
	if insertErr != nil {
		expectation.WillReturnError(insertErr)
		return
	}
	expectation.WillReturnResult(result)
	if status == "failed" {
		mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs("REQUIREMENT", "req-1", agentRequirementChangeProjectionAction, "user-1", nil, nil, "{}", agentWorkItemFailedProjectionMatcher{actionID: actionID}, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	}
}

// T74（QC 2026-08-25）：建工作项未指定经办人时必须挂创建人本人，不再建成「未分配」。
// QC 现场截图里 Abee 建的子任务经办人是「未分配」，与建 Bug（T69.1）、单条建需求（T66c）、
// 批量建需求/Bug（T69.2/T63）已统一的「未指定就挂创建人」口径不一致，这里补齐最后一处。
func TestDefaultAgentWorkItemAssigneeFallsBackToCreator(t *testing.T) {
	const actorID = "aaaaaaaa-0000-4000-8000-000000000009"

	if got := defaultAgentWorkItemAssignee("", actorID); got != actorID {
		t.Fatalf("empty assignee must default to the creator %q, got %q", actorID, got)
	}
	// 只有空白字符也算没指定——否则会拿空串去建一个既不是未分配、也不是任何人的经办人。
	if got := defaultAgentWorkItemAssignee("   ", actorID); got != actorID {
		t.Fatalf("blank assignee must default to the creator %q, got %q", actorID, got)
	}
}

func TestDefaultAgentWorkItemAssigneeKeepsExplicitAssignee(t *testing.T) {
	const actorID = "aaaaaaaa-0000-4000-8000-000000000009"
	const explicit = "bbbbbbbb-0000-4000-8000-000000000001"

	if got := defaultAgentWorkItemAssignee(explicit, actorID); got != explicit {
		t.Fatalf("explicit assignee must win over the creator default, got %q", got)
	}
}

// actorID 取不到时宁可维持旧的未分配行为，也不能写入一个空串当经办人。
func TestDefaultAgentWorkItemAssigneeStaysEmptyWithoutActor(t *testing.T) {
	if got := defaultAgentWorkItemAssignee("", ""); got != "" {
		t.Fatalf("missing actor must leave the assignee empty, got %q", got)
	}
}

// 防回归：更新路径不传 assignee 表示「不动这个字段」，绝不能被创建侧的默认值口径带上。
func TestAgentWorkItemUpdatePatchWithoutAssigneeStaysNil(t *testing.T) {
	raw := []byte(`{"work_item_id":"wi-1","patch":{"title":"新标题"}}`)
	got, err := decodeAgentWorkItemUpdateArguments(raw)
	if err != nil {
		t.Fatalf("decode update arguments: %v", err)
	}
	if got.Patch.AssigneeUserID != nil {
		t.Fatalf("update patch must leave assignee untouched, got %v", *got.Patch.AssigneeUserID)
	}
}

// Failed writes project an empty change list, never changes from a rolled-back action.
type agentWorkItemFailedProjectionMatcher struct{ actionID string }

func (m agentWorkItemFailedProjectionMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var stored map[string]any
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return false
	}
	changes, ok := stored["changeRecords"].([]any)
	return ok && len(changes) == 0 && stored["executionStatus"] == "failed" &&
		stored["requirementChangeProjection"] == true && stored["sourceActionId"] == m.actionID &&
		stored["sourceResourceType"] == "WORK_ITEM" && stored["sourceResourceId"] == "work-1" &&
		stored["resultSummary"] == "agent action audit write failed: audit insert failed"
}

func TestAgentTransactionWorkItemServiceCreatedWebhookUsesTransaction(t *testing.T) {
	for _, fails := range []bool{false, true} {
		name := "commit"
		if fails {
			name = "outbox_failure_rolls_back"
		}
		t.Run(name, func(t *testing.T) {
			logic, mock, closeDB := newAgentAuditTestLogic(t)
			defer closeDB()
			// Configure the real repository so the transaction must bind its SQL writes.
			logic.svcCtx.WebhookRepo = repo.NewWebhookRepository(logic.svcCtx.DefaultDB)
			mock.ExpectBegin()
			outbox := mock.ExpectExec(`(?is)INSERT INTO "webhook_events"`)
			outboxErr := errors.New("outbox unavailable")
			if fails {
				outbox.WillReturnError(outboxErr)
				mock.ExpectRollback()
			} else {
				outbox.WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			err := logic.lifecycle.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				txLogic := *logic
				txLogic.lifecycle, txLogic.svcCtx = tx, tx.svcCtx
				service := newAgentTransactionWorkItemService(&txLogic)
				service.webhookInTransaction = true
				return service.publishWorkItemWebhookEvent(&model.WorkItems{Id: "work-1", WorkItemType: "requirement", Title: "Created title"}, workItemWebhookContext{EventType: "work_item.created", SpaceID: "space-1", SpaceName: "Space"})
			})
			if fails && !errors.Is(err, outboxErr) {
				t.Fatalf("outbox failure lost: %v", err)
			}
			if !fails && err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
