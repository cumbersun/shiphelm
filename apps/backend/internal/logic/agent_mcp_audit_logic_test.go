package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type agentAuditContextMatcher struct {
	status                    string
	actionID                  string
	forbidden                 string
	required                  string
	expectedMCPClientID       string
	omitMCPClientID           bool
	expectedConfirmationMode  string
	expectedAuthorizationNote string
}

func (m agentAuditContextMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var stored map[string]any
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return false
	}
	required := []string{
		"via", "sourceApp", "actionId", "intent", "mcpTool",
		"resultSchemaVersion", "executionStatus", "resultSummary", "resultRef", "result", "changeRecords", "agentChangeRecords",
	}
	for _, key := range required {
		if _, exists := stored[key]; !exists {
			return false
		}
	}
	if m.expectedConfirmationMode != "" && (stored["confirmationMode"] != m.expectedConfirmationMode || stored["authorizationNote"] != m.expectedAuthorizationNote) {
		return false
	}
	if m.expectedMCPClientID != "" && stored["mcpClientId"] != m.expectedMCPClientID {
		return false
	}
	if _, exists := stored["mcpClientId"]; m.omitMCPClientID && exists {
		return false
	}
	return stored["via"] == "agent" &&
		stored["actionId"] == m.actionID &&
		stored["executionStatus"] == m.status &&
		(m.forbidden == "" || !strings.Contains(raw, m.forbidden)) &&
		(m.required == "" || strings.Contains(raw, m.required))
}

type agentRequirementProjectionContextMatcher struct {
	status   string
	actionID string
	required string
}

func (m agentRequirementProjectionContextMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	var stored map[string]any
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return false
	}
	changeRecords, ok := stored["changeRecords"].([]any)
	return ok &&
		stored["requirementChangeProjection"] == true &&
		stored["sourceActionId"] == m.actionID &&
		stored["executionStatus"] == m.status &&
		len(changeRecords) > 0 &&
		(m.required == "" || strings.Contains(raw, m.required))
}

func newAgentAuditTestLogic(t *testing.T) (*AgentMCPLogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	conn := sqladapter.ModelConn(sqlx.NewSqlConnFromDB(db))
	svcCtx := &svc.ServiceContext{DefaultDB: gormDB}
	svcCtx.ModelStores = svc.NewModelStores(conn, gormDB)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewAgentMCPLogic(ctx, svcCtx)
	logic.now = func() time.Time { return time.Unix(1720000020, 0).UTC() }
	return logic, mock, func() { _ = db.Close() }
}

func expectAgentAuditInsert(mock sqlmock.Sqlmock, status, actionID string) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: status, actionID: actionID, expectedMCPClientID: "agent-orchestrator"}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
}

func expectAgentCreateAuditInsert(mock sqlmock.Sqlmock, status, actionID, requirementID string, result driver.Result, insertErr error) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	expectation := mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", requirementID, "AGENT_REQUIREMENT_CREATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: status, actionID: actionID, expectedMCPClientID: "agent-orchestrator"}, sqlmock.AnyArg(),
	)
	if insertErr != nil {
		expectation.WillReturnError(insertErr)
		return
	}
	expectation.WillReturnResult(result)
}

func testAgentAuditMeta(actionID string) AgentAuditMeta {
	return AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.requirement.update", Intent: "requirement.update",
		ResourceType: "REQUIREMENT", ResourceID: "req-1", ActionType: "AGENT_REQUIREMENT_UPDATE",
		SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator",
	}
}

func TestInsertAgentActionAuditOmitsMissingClientID(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000099"
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "succeeded", actionID: actionID, omitMCPClientID: true}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.insertAgentActionAudit(AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.requirement.update", Intent: "requirement.update",
		ResourceType: "REQUIREMENT", ResourceID: "req-1", ActionType: "AGENT_REQUIREMENT_UPDATE",
		SourceApp: "agent-mcp",
	}, &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result: map[string]any{"id": "req-1"}, ChangeRecords: []types.AgentChangeRecord{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentActionTransactionCommitsBusinessAndAuditTogether(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	mock.ExpectBegin()
	expectAgentAuditInsert(mock, "succeeded", actionID)
	mock.ExpectCommit()

	result, err := logic.withAgentActionTransaction(testAgentAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if tx == logic || tx.svcCtx == logic.svcCtx {
			t.Fatal("execute must receive transaction-bound logic")
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID, Result: map[string]any{"id": "req-1"},
			ResultRef: "/api/agent/actions/" + actionID + "/result", ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	})
	if err != nil || result == nil || !result.OK {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeFailedAgentAuditMetaDropsUnverifiedUUIDTarget(t *testing.T) {
	meta := AgentAuditMeta{ResourceID: "not-a-uuid"}
	if got := sanitizeFailedAgentAuditMeta(meta, fmt.Errorf("%w: invalid target", ErrAgentValidation)); got.ResourceID != "" {
		t.Fatalf("resource id=%q", got.ResourceID)
	}
	valid := "00000000-0000-4000-8000-000000000001"
	meta.ResourceID = valid
	if got := sanitizeFailedAgentAuditMeta(meta, model.ErrNotFound); got.ResourceID != valid {
		t.Fatalf("valid resource id=%q", got.ResourceID)
	}
}

func TestAgentActionTransactionRollsBackBeforeWritingFailedAudit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	businessErr := errors.New("business execution failed")
	mock.ExpectBegin()
	mock.ExpectRollback()
	expectAgentAuditInsert(mock, "failed", actionID)

	_, err := logic.withAgentActionTransaction(testAgentAuditMeta(actionID), func(*AgentMCPLogic) (*types.AgentActionResponse, error) {
		return nil, businessErr
	})
	if !errors.Is(err, businessErr) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureFailedActionAuditMakesPreTransactionFailureQueryable(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000011"
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs" where context ->> 'actionId' = \$1 and actor_id = \$2 order by created_at desc limit 1`).
		WithArgs(actionID, "user-1").WillReturnError(sql.ErrNoRows)
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", nil, "AGENT_REQUIREMENT_CREATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "failed", actionID: actionID, expectedMCPClientID: "agent-orchestrator"}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.EnsureFailedActionAudit(types.AgentMCPContext{
		ActionID: actionID, MCPTool: "codrive.requirement.create", SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator", RequestID: "request-1",
	}, fmt.Errorf("%w: title is required", ErrAgentValidation))
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentFailedActionAuditMetaCoversEveryWriteTool(t *testing.T) {
	tools := []string{
		"codrive.project.create", "codrive.project.update",
		"codrive.requirement.create", "codrive.requirement.update", "codrive.node.assign",
		"codrive.work_item.create", "codrive.work_item.delete", "codrive.work_item.update", "codrive.node.transition",
		"codrive.stage.advance", "codrive.gate.pass", "codrive.bug.create",
		"codrive.comment.save", "codrive.bug.update", "codrive.bug.remind",
	}
	for _, tool := range tools {
		meta, ok := agentFailedActionAuditMeta(types.AgentMCPContext{ActionID: "act-1", MCPTool: tool})
		if !ok || meta.ActionType == "" || meta.ResourceType == "" || meta.Intent == "" {
			t.Fatalf("tool=%s meta=%+v ok=%v", tool, meta, ok)
		}
	}
	if _, ok := agentFailedActionAuditMeta(types.AgentMCPContext{MCPTool: "codrive.unknown"}); ok {
		t.Fatal("unknown tool must not create an audit row")
	}
}

func TestAgentActionTransactionRejectsInvalidSuccessEnvelope(t *testing.T) {
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	tests := []struct {
		name     string
		response *types.AgentActionResponse
	}{
		{
			name: "non-final status",
			response: &types.AgentActionResponse{
				OK: true, Status: "pending", ActionID: actionID, ChangeRecords: []types.AgentChangeRecord{},
			},
		},
		{
			name: "succeeded with false ok",
			response: &types.AgentActionResponse{
				OK: false, Status: "succeeded", ActionID: actionID, ChangeRecords: []types.AgentChangeRecord{},
			},
		},
		{
			name: "failed returned without execute error",
			response: &types.AgentActionResponse{
				OK: false, Status: "failed", ActionID: actionID, ChangeRecords: []types.AgentChangeRecord{},
			},
		},
		{
			name: "failed with true ok",
			response: &types.AgentActionResponse{
				OK: true, Status: "failed", ActionID: actionID, ChangeRecords: []types.AgentChangeRecord{},
			},
		},
		{
			name: "mismatched action id",
			response: &types.AgentActionResponse{
				OK: true, Status: "succeeded", ActionID: "act-other", ChangeRecords: []types.AgentChangeRecord{},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			logic, mock, closeDB := newAgentAuditTestLogic(t)
			defer closeDB()
			mock.ExpectBegin()
			mock.ExpectRollback()
			expectAgentAuditInsert(mock, "failed", actionID)

			_, err := logic.withAgentActionTransaction(testAgentAuditMeta(actionID), func(*AgentMCPLogic) (*types.AgentActionResponse, error) {
				return tt.response, nil
			})
			if !errors.Is(err, ErrAgentActionContract) {
				t.Fatalf("err=%v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAgentActionAuditInsertFailureRollsBackBusinessSQL(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	auditQuery := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("update requirements set title = $1 where id = $2")).
		WithArgs("after", "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	const secretMarker = "password=secret SQLSTATE 23505 audit_logs"
	mock.ExpectExec(regexp.QuoteMeta(auditQuery)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "succeeded", actionID: actionID}, sqlmock.AnyArg(),
	).WillReturnError(errors.New(secretMarker))
	mock.ExpectRollback()
	mock.ExpectExec(regexp.QuoteMeta(auditQuery)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "failed", actionID: actionID, required: secretMarker}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))

	_, err := logic.withAgentActionTransaction(testAgentAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if result := tx.svcCtx.DefaultDB.Exec("update requirements set title = ? where id = ?", "after", "req-1"); result.Error != nil {
			return nil, result.Error
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID, Result: map[string]any{"id": "req-1"},
			ResultRef: "/api/agent/actions/" + actionID + "/result", ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	})
	if !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFailedAgentActionResponsePreservesBackendDiagnostics(t *testing.T) {
	const secretMarker = "password=secret SQLSTATE 23505 audit_logs"
	tests := []struct {
		name     string
		err      error
		wantCode string
	}{
		{
			name:     "audit write failure",
			err:      fmt.Errorf("%w: %s", ErrAgentAuditWrite, secretMarker),
			wantCode: "AUDIT_WRITE_FAILED",
		},
		{
			name:     "unclassified internal failure",
			err:      errors.New(secretMarker),
			wantCode: "PLATFORM_5XX",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := failedAgentActionResponse("act-1", tt.err)
			if response.Error == nil || response.Error.Code != tt.wantCode || !strings.Contains(response.Error.Message, secretMarker) {
				t.Fatalf("error=%+v", response.Error)
			}
			payload, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(payload), secretMarker) {
				t.Fatalf("persisted action result lost backend error: %s", payload)
			}
		})
	}
}

func TestCreateRequirementAuditUsesAuthenticatedActorAndCreatedResource(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000002"
	meta := AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.requirement.create", Intent: "requirement.create",
		ResourceType: "REQUIREMENT", ActionType: "AGENT_REQUIREMENT_CREATE",
		SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator",
	}
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("insert into requirements(id) values ($1)")).
		WithArgs("req-created").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAgentCreateAuditInsert(mock, "succeeded", actionID, "req-created", sqlmock.NewResult(1, 1), nil)
	mock.ExpectCommit()

	result, err := logic.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if result := tx.svcCtx.DefaultDB.Exec("insert into requirements(id) values (?)", "req-created"); result.Error != nil {
			return nil, result.Error
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID,
			Result: map[string]any{"id": "req-created", "title": "safe summary"},
			ChangeRecords: []types.AgentChangeRecord{{
				Field: "requirement.created", Before: nil,
				After: map[string]any{"id": "req-created", "title": "safe summary"},
			}},
		}, nil
	})
	if err != nil || result == nil || result.ActionID != actionID {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCreateRequirementAuditFailureRollsBackCreatedRequirementAndWritesFailedResult(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000003"
	meta := AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.requirement.create", Intent: "requirement.create",
		ResourceType: "REQUIREMENT", ActionType: "AGENT_REQUIREMENT_CREATE",
		SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator",
	}
	auditErr := errors.New("audit insert failed")
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("insert into requirements(id) values ($1)")).
		WithArgs("req-created").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAgentCreateAuditInsert(mock, "succeeded", actionID, "req-created", nil, auditErr)
	mock.ExpectRollback()
	expectAgentCreateAuditInsert(mock, "failed", actionID, "req-created", sqlmock.NewResult(1, 1), nil)

	_, err := logic.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if result := tx.svcCtx.DefaultDB.Exec("insert into requirements(id) values (?)", "req-created"); result.Error != nil {
			return nil, result.Error
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID,
			Result: map[string]any{"id": "req-created"}, ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	})
	if !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInsertAgentActionAuditWritesReadableRequirementProjection(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000088"
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"WORK_ITEM", "work-1", "AGENT_WORK_ITEM_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{
			status: "succeeded", actionID: actionID,
			required: "状态：待处理 → 已完成",
		},
		sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", agentRequirementChangeProjectionAction, "user-1", nil, nil, "{}",
		agentRequirementProjectionContextMatcher{
			status: "succeeded", actionID: actionID,
			required: "状态：待处理 → 已完成",
		},
		sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))

	err := logic.insertAgentActionAudit(AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.work_item.update", Intent: "work_item.update",
		ResourceType: "WORK_ITEM", ResourceID: "work-1", ActionType: "AGENT_WORK_ITEM_UPDATE",
	}, &types.AgentActionResponse{
		OK: true, Status: "succeeded", ActionID: actionID,
		Result: map[string]any{"id": "work-1", "requirement_id": "req-1"},
		ChangeRecords: []types.AgentChangeRecord{{
			Field: "status", Before: "pending", After: "done",
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFormatAgentChangeRecordSummariesUsesReadableValues(t *testing.T) {
	records := []types.AgentChangeRecord{
		{Field: "assignee_user_id", Before: "user-old", After: "user-new"},
		{Field: "owner_user_ids", Before: []string{"user-old"}, After: []string{}},
		{Field: "nodes.node-1.members", Before: []string{"user-old"}, After: []string{"user-new"}},
		{Field: "members", Before: []map[string]any{{"roleKey": "pm", "users": []string{"user-old"}}}, After: []map[string]any{{"roleKey": "pm", "users": []string{"user-new"}}}},
		{Field: "description", Before: "", After: "补充说明"},
		{Field: "status", Before: "active", After: "closed"},
		{Field: "work_item.created", Before: nil, After: map[string]any{"id": "work-1", "title": "技术架构预研"}},
		{Field: "bug.remind", Before: nil, After: map[string]any{"sent": true, "target_user_name": "Snow-BE-WEB3"}},
	}
	got := formatAgentChangeRecordSummaries(records, map[string]string{
		"user-old": "Tyler-BE-WEB3",
		"user-new": "Snow-BE-WEB3",
	})
	want := []string{
		"负责人：Tyler-BE-WEB3 → Snow-BE-WEB3",
		"负责人：Tyler-BE-WEB3 → 未分配",
		"节点成员：Tyler-BE-WEB3 → Snow-BE-WEB3",
		"需求成员：pm：Tyler-BE-WEB3 → pm：Snow-BE-WEB3",
		"描述：未设置 → 补充说明",
		"状态：进行中 → 已完成",
		"创建任务：技术架构预研",
		"Bug 催办：未设置 → 已发送给 Snow-BE-WEB3",
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got=%v want=%v", got, want)
	}
}

func TestAgentActionResultSummaryUsesFailureMessage(t *testing.T) {
	response := &types.AgentActionResponse{
		Status: "failed",
		Error:  &types.AgentActionError{Message: "负责人不可分配到当前项目"},
	}
	if got := agentActionResultSummary(AgentAuditMeta{Intent: "work_item.update"}, response); got != response.Error.Message {
		t.Fatalf("summary=%q", got)
	}
}

func TestAgentActionResponseFromAuditPrefersMachineChangeRecords(t *testing.T) {
	row := &model.AuditLogs{Context: `{
		"executionStatus":"succeeded",
		"changeRecords":["负责人：Tyler → Snow"],
		"agentChangeRecords":[{"field":"assignee_user_id","before":"user-old","after":"user-new"}]
	}`}
	response, err := agentActionResponseFromAudit(row, "act-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(response.ChangeRecords) != 1 || response.ChangeRecords[0].Field != "assignee_user_id" {
		t.Fatalf("change records=%+v", response.ChangeRecords)
	}
}

// T57（P0-2）：单条写路径的幂等重放。与批量工具的 TestReplayAgentBugBatchCreate* 系列
// 同一套纪律，只是查重键从 resource_id（批次号）换成了 context JSON 里的 idempotencyKey。

func TestReplayAgentActionByIdempotencyKeyReturnsNilWhenNoPriorAttempt(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id`).
		WithArgs("key-1", "actor-1", time.Time{}).
		WillReturnError(sql.ErrNoRows)

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_BUG_CREATE")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result != nil {
		t.Fatalf("expected no replay, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyReturnsStoredResultOnRepeatSubmission(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	storedContext := `{"actionId":"act-original","executionStatus":"succeeded","resultRef":"/api/agent/actions/act-original/result","result":{"id":"bug-1","bug_no":"BUG-1","title":"重复提交同一份内容"},"agentChangeRecords":[]}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id`).
		WithArgs("key-1", "actor-1", time.Time{}).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "BUG", "bug-1", "AGENT_BUG_CREATE", "actor-1", nil, nil, "{}", storedContext, time.Now()))

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_BUG_CREATE")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result == nil {
		t.Fatal("expected a replayed result")
	}
	if !result.OK || result.Status != "succeeded" || result.ActionID != "act-original" {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyIgnoresPriorFailure(t *testing.T) {
	// 失败没有产生真实副作用，没有可重放的理由——命中了但状态是 failed 时，
	// 必须让调用方按正常流程重跑，不能把失败结果当"重放成功"糊弄回去。
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	storedContext := `{"actionId":"act-original","executionStatus":"failed","resultRef":"/api/agent/actions/act-original/result","result":null,"agentChangeRecords":[],"error":{"code":"VALIDATION_FAILED","message":"boom"}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id`).
		WithArgs("key-1", "actor-1", time.Time{}).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "BUG", "", "AGENT_BUG_CREATE", "actor-1", nil, nil, "{}", storedContext, time.Now()))

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_BUG_CREATE")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result != nil {
		t.Fatalf("a prior failure must not be replayed as success, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// TestWithAgentActionTransactionShortCircuitsOnIdempotencyHit 是这次修复最关键的一条断言：
// 命中幂等键时，execute 闭包完全不应该被调用——不是"调用了但结果被丢弃"，是根本不跑，
// 这才是 T56 P0-2 那次实测复现（两轮独立确认各自建出一条记录）真正被堵住的证据。
// 同时钉死两条容易漏的细节：(1) 响应里的 action_id 必须换成这次调用的新 id，而不是原样
// 吐出旧记录的 id——不换的话 agent-mcp 的 toBackendWriteToolResult 会因为"响应 action_id
// 对不上请求 action_id"而误判成 DELIVERY_STATUS_UNKNOWN；(2) 仍然要补一条新的审计记录
// （挂新 action_id），不然模型拿新 action_id 去查 codrive.action.result 会查不到。
func TestWithAgentActionTransactionShortCircuitsOnIdempotencyHit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	originalActionID := "act-original"
	newActionID := "act_1720000020000_00000000-0000-4000-8000-000000000077"
	storedContext := `{"actionId":"act-original","executionStatus":"succeeded","resultRef":"/api/agent/actions/act-original/result","result":{"id":"req-1"},"agentChangeRecords":[]}`
	// requirement.update 属收紧族：查重带 10 分钟下界，命中后还要确认原记录之后该需求没被动过。
	originalCreatedAt := time.Unix(1720000020, 0).UTC().Add(-2 * time.Minute)
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", time.Unix(1720000020, 0).UTC().Add(-10*time.Minute)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}", storedContext, originalCreatedAt))
	mock.ExpectQuery(`(?is)select exists\(select 1 from "public"\."audit_logs" where resource_type = \$1 and resource_id = \$2 and created_at > \$3\)`).
		WithArgs("REQUIREMENT", "req-1", originalCreatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	expectAgentAuditInsert(mock, "succeeded", newActionID)

	executed := false
	meta := testAgentAuditMeta(newActionID)
	meta.IdempotencyKey = "key-1"
	response, err := logic.withAgentActionTransaction(meta, func(*AgentMCPLogic) (*types.AgentActionResponse, error) {
		executed = true
		return nil, fmt.Errorf("execute must not run on an idempotency hit")
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if executed {
		t.Fatal("execute closure ran despite a matching idempotency key — the duplicate-write gap is not closed")
	}
	if response == nil || response.ActionID != newActionID {
		t.Fatalf("expected the response stamped with THIS call's action_id (%s), got %+v", newActionID, response)
	}
	if response.ResultRef != fmt.Sprintf("/api/agent/actions/%s/result", newActionID) {
		t.Fatalf("result_ref must point at the new action_id, got %q", response.ResultRef)
	}
	if response.ActionID == originalActionID {
		t.Fatal("must not leak the original stored action_id back to the caller")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 幂等重放分族（2026-09-10）。test 库两起真事故的复盘：node.assign 隔 6 小时被重放、
// requirement.update「终止」隔 7 天被重放（中间已恢复进行中）。改状态族的命中条件收紧为
// "窗口内 + 原记录之后该资源没被动过"，创建族维持 T57 原语义。

func TestAgentIdempotencyReplayPolicySplitsCreateFromStateChange(t *testing.T) {
	for _, actionType := range []string{"AGENT_BUG_CREATE", "AGENT_REQUIREMENT_CREATE", "AGENT_WORK_ITEM_CREATE", "AGENT_PROJECT_CREATE", "AGENT_COMMENT_SAVE", "AGENT_ACTIVITY_CREATE", "AGENT_ARTIFACT_UPLOAD"} {
		if got := agentIdempotencyReplayPolicyFor(actionType); got != agentIdempotencyReplayAlways {
			t.Fatalf("%s: expected create family, got %v", actionType, got)
		}
	}
	for _, actionType := range []string{"AGENT_NODE_ASSIGN", "AGENT_REQUIREMENT_UPDATE", "AGENT_BUG_UPDATE", "AGENT_WORK_ITEM_UPDATE", "AGENT_WORK_ITEM_DELETE", "AGENT_PROJECT_UPDATE", "AGENT_PROJECT_REQUIREMENTS_LINK", "AGENT_NODE_COMPLETE", "AGENT_GATE_PASS", "AGENT_STAGE_ADVANCE", "AGENT_REVIEW_ACT", "AGENT_BUG_REMIND", "AGENT_ACTIVITY_UPDATE"} {
		if got := agentIdempotencyReplayPolicyFor(actionType); got != agentIdempotencyReplayGuarded {
			t.Fatalf("%s: expected guarded family, got %v", actionType, got)
		}
	}
	// 没登记的新动作类型必须落到收紧族：漏登记只会少重放一次，不能把真实意图吞掉。
	if got := agentIdempotencyReplayPolicyFor("AGENT_SOMETHING_NEW"); got != agentIdempotencyReplayGuarded {
		t.Fatalf("unregistered action type must default to guarded, got %v", got)
	}
	if got := agentIdempotencyReplayPolicyFor(""); got != agentIdempotencyReplayGuarded {
		t.Fatalf("empty action type must default to guarded, got %v", got)
	}
}

func guardedReplayStoredContext() string {
	return `{"actionId":"act-original","executionStatus":"succeeded","resultRef":"/api/agent/actions/act-original/result","result":{"requirement_id":"req-1","assignments":[{"node_id":"node-1","user_ids":["u-a"]}]},"agentChangeRecords":[]}`
}

func TestReplayAgentActionByIdempotencyKeyGuardedReplaysWithinWindowWhenUntouched(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	now := time.Unix(1720000020, 0).UTC()
	originalCreatedAt := now.Add(-3 * time.Minute)
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", now.Add(-10*time.Minute)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "REQUIREMENT", "req-1", "AGENT_NODE_ASSIGN", "user-1", nil, nil, "{}", guardedReplayStoredContext(), originalCreatedAt))
	mock.ExpectQuery(`(?is)select exists\(select 1 from "public"\."audit_logs" where resource_type = \$1 and resource_id = \$2 and created_at > \$3\)`).
		WithArgs("REQUIREMENT", "req-1", originalCreatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_NODE_ASSIGN")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result == nil || result.Status != "succeeded" {
		t.Fatalf("expected replay within window with no later writes, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyGuardedSkipsWhenResourceTouchedSince(t *testing.T) {
	// 指派 A → 清空 → 再指派 A：第三步与第一步内容相同、也在窗口内，
	// 但第二步在审计上留下了痕迹，原记录已不代表当前状态，必须真执行。
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	now := time.Unix(1720000020, 0).UTC()
	originalCreatedAt := now.Add(-3 * time.Minute)
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", now.Add(-10*time.Minute)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "REQUIREMENT", "req-1", "AGENT_NODE_ASSIGN", "user-1", nil, nil, "{}", guardedReplayStoredContext(), originalCreatedAt))
	mock.ExpectQuery(`(?is)select exists\(select 1 from "public"\."audit_logs" where resource_type = \$1 and resource_id = \$2 and created_at > \$3\)`).
		WithArgs("REQUIREMENT", "req-1", originalCreatedAt).
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_NODE_ASSIGN")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result != nil {
		t.Fatalf("resource was modified after the original write; must re-execute, got replay %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyGuardedSkipsOutsideWindow(t *testing.T) {
	// 窗口外的原记录被 SQL 的 created_at 下界直接排除，连"有没有被动过"都不用再查。
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	now := time.Unix(1720000020, 0).UTC()
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", now.Add(-10*time.Minute)).
		WillReturnError(sql.ErrNoRows)

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_REQUIREMENT_UPDATE")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result != nil {
		t.Fatalf("expected no replay outside the window, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyGuardedHonorsConfiguredWindow(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	logic.svcCtx.Config.AgentMCP.IdempotencyReplayWindowSeconds = 90
	now := time.Unix(1720000020, 0).UTC()
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", now.Add(-90*time.Second)).
		WillReturnError(sql.ErrNoRows)

	if _, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_BUG_UPDATE"); err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentActionByIdempotencyKeyCreateFamilyIgnoresWindowAndLaterWrites(t *testing.T) {
	// 创建族维持 T57 原语义：不设时间下界（since 传零值）、也不查后续变更。
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	storedContext := `{"actionId":"act-original","executionStatus":"succeeded","resultRef":"/api/agent/actions/act-original/result","result":{"id":"bug-1"},"agentChangeRecords":[]}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*idempotencyKey.*actor_id.*created_at > \$3`).
		WithArgs("key-1", "user-1", time.Time{}).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", "BUG", "bug-1", "AGENT_BUG_CREATE", "user-1", nil, nil, "{}", storedContext, time.Unix(1720000020, 0).UTC().Add(-30*24*time.Hour)))

	result, err := logic.replayAgentActionByIdempotencyKey("key-1", "AGENT_BUG_CREATE")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result == nil || result.Status != "succeeded" {
		t.Fatalf("create family must replay regardless of age, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestInsertAgentActionAuditPreservesPreauthorization(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000099"
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs("REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: "succeeded", actionID: actionID, expectedConfirmationMode: "preauthorized", expectedAuthorizationNote: "用户授权该需求摘要自动更新"}, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(1, 1))
	meta := testAgentAuditMeta(actionID)
	meta.ConfirmationMode = "preauthorized"
	meta.AuthorizationNote = "用户授权该需求摘要自动更新"
	if err := logic.insertAgentActionAudit(meta, &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: actionID, Result: map[string]any{"id": "req-1"}, ChangeRecords: []types.AgentChangeRecord{}}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentActionTransactionIsolatesReposAndFollowsLiveConfigConcurrently(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()

	baseMappingRepo := repo.NewKnowledgeMappingRepository(logic.svcCtx.DefaultDB)
	baseCommentRepo := repo.NewCommentRepository(logic.svcCtx.DefaultDB)
	logic.svcCtx.KnowledgeMappingRepo = baseMappingRepo
	logic.svcCtx.CommentRepo = baseCommentRepo
	oldCfg := config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromOldTable}
	newCfg := config.Config{RequirementBusinessReadFromTable: config.RequirementBusinessReadFromNewTable}
	logic.svcCtx.Config = oldCfg

	stopConfig := make(chan struct{})
	var cfgWG sync.WaitGroup
	cfgWG.Add(1)
	go func() {
		defer cfgWG.Done()
		for i := 0; ; i++ {
			select {
			case <-stopConfig:
				logic.svcCtx.SetLiveConfig(&newCfg)
				return
			default:
				if i%2 == 0 {
					logic.svcCtx.SetLiveConfig(&newCfg)
				} else {
					logic.svcCtx.SetLiveConfig(&oldCfg)
				}
			}
		}
	}()

	// 1) Commit path: local repos replaced inside transaction, base untouched.
	commitActionID := "act_1720000020000_00000000-0000-4000-8000-000000000101"
	mock.ExpectBegin()
	expectAgentAuditInsert(mock, "succeeded", commitActionID)
	mock.ExpectCommit()

	res, err := logic.withAgentActionTransaction(testAgentAuditMeta(commitActionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if tx.svcCtx == logic.svcCtx {
			return nil, errors.New("expected transaction-scoped ServiceContext")
		}
		if tx.svcCtx.KnowledgeMappingRepo == baseMappingRepo || tx.svcCtx.CommentRepo == baseCommentRepo {
			return nil, errors.New("expected transaction-scoped KnowledgeMappingRepo and CommentRepo")
		}
		_ = tx.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable()
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: commitActionID, Result: map[string]any{"id": "req-1"},
			ResultRef: "/api/agent/actions/" + commitActionID + "/result", ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	})
	if err != nil || res == nil || !res.OK {
		t.Fatalf("commit path failed: res=%+v err=%v", res, err)
	}

	// 2) Rollback path: business write rolls back, failed audit still writes via base svcCtx.
	rollbackActionID := "act_1720000020000_00000000-0000-4000-8000-000000000102"
	rollbackErr := errors.New("simulated business failure")
	mock.ExpectBegin()
	mock.ExpectRollback()
	expectAgentAuditInsert(mock, "failed", rollbackActionID)

	_, err = logic.withAgentActionTransaction(testAgentAuditMeta(rollbackActionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		_ = tx.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable()
		return nil, rollbackErr
	})
	if !errors.Is(err, rollbackErr) {
		t.Fatalf("rollback path err=%v want=%v", err, rollbackErr)
	}

	close(stopConfig)
	cfgWG.Wait()

	if logic.svcCtx.KnowledgeMappingRepo != baseMappingRepo || logic.svcCtx.CommentRepo != baseCommentRepo {
		t.Fatal("base ServiceContext repos must remain unchanged after agent action transactions")
	}
	if !logic.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable() {
		t.Fatal("base ServiceContext must observe live config update")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
