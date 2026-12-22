package logic

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestActionResultMissingIsFinalNotPending(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	auditModel := model.NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	svcCtx := &svc.ServiceContext{
		Config:      config.Config{AgentMCP: config.AgentMCPConf{}},
		ModelStores: svc.ModelStores{AuditLogsModel: auditModel},
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	logic := NewAgentMCPLogic(ctx, svcCtx)
	query := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where context ->> 'actionId' = $1 and actor_id = $2 order by created_at desc limit 1`

	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	columns := []string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(actionID, "user-1").WillReturnRows(sqlmock.NewRows(columns))
	findAnyQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where 1=1 AND context ->> 'actionId' = $1 AND created_at >= to_timestamp($2) AND created_at <= to_timestamp($3) order by created_at desc limit 1 offset 0`
	mock.ExpectQuery(regexp.QuoteMeta(findAnyQuery)).WithArgs(actionID, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows(columns))
	if _, err := logic.GetActionResult(actionID); !errors.Is(err, ErrAgentActionNotFound) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActionResultAllowsRelatedRequirementAuditReader(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	auditModel := model.NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{
		Id:        "req-1",
		CreatedBy: sql.NullString{String: "reader-1", Valid: true},
	})
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: auditModel},
	}
	logic := NewAgentMCPLogic(ctxWithUserAndPermission("reader-1", map[string]interface{}{}), svcCtx)
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000002"
	query := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where 1=1 AND context ->> 'actionId' = $1 AND created_at >= to_timestamp($2) AND created_at <= to_timestamp($3) order by created_at desc limit 1 offset 0`
	columns := []string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}
	actorQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where context ->> 'actionId' = $1 and actor_id = $2 order by created_at desc limit 1`
	mock.ExpectQuery(regexp.QuoteMeta(actorQuery)).WithArgs(actionID, "reader-1").WillReturnRows(sqlmock.NewRows(columns))
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(actionID, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows(columns).AddRow(
		"audit-1", "REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "actor-1", nil, nil, "{}",
		`{"executionStatus":"succeeded","result":{"id":"req-1"},"changeRecords":[]}`,
		time.Now(),
	))

	result, err := logic.GetActionResult(actionID)
	if err != nil || !result.OK {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestActionResultHidesActionFromUnrelatedUser(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	auditModel := model.NewAuditLogsModel(sqlx.NewSqlConnFromDB(db))
	requirements := newFakeRequirementsModel()
	requirements.seed(&model.Requirements{Id: "req-1", CreatedBy: sql.NullString{String: "owner-1", Valid: true}})
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: requirements, AuditLogsModel: auditModel},
	}
	logic := NewAgentMCPLogic(ctxWithUserAndPermission("stranger-1", map[string]interface{}{}), svcCtx)
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000003"
	query := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where 1=1 AND context ->> 'actionId' = $1 AND created_at >= to_timestamp($2) AND created_at <= to_timestamp($3) order by created_at desc limit 1 offset 0`
	columns := []string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}
	actorQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"."audit_logs" where context ->> 'actionId' = $1 and actor_id = $2 order by created_at desc limit 1`
	mock.ExpectQuery(regexp.QuoteMeta(actorQuery)).WithArgs(actionID, "stranger-1").WillReturnRows(sqlmock.NewRows(columns))
	mock.ExpectQuery(regexp.QuoteMeta(query)).WithArgs(actionID, sqlmock.AnyArg(), sqlmock.AnyArg()).WillReturnRows(sqlmock.NewRows(columns).AddRow(
		"audit-1", "REQUIREMENT", "req-1", "AGENT_REQUIREMENT_UPDATE", "actor-1", nil, nil, "{}",
		`{"executionStatus":"succeeded","result":{"id":"req-1"},"changeRecords":[]}`,
		time.Now(),
	))

	if _, err := logic.GetActionResult(actionID); !errors.Is(err, ErrAgentActionNotFound) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentActionResultMapsStoredResultAndChanges(t *testing.T) {
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	row := &model.AuditLogs{Context: `{
		"executionStatus":"succeeded",
		"result":{"id":"req-1","priority":"P1"},
		"resultRef":"/api/agent/actions/act/result",
		"changeRecords":[{"field":"priority","before":"P2","after":"P1"}]
	}`}

	result, err := agentActionResponseFromAudit(row, actionID)
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Status != "succeeded" || len(result.ChangeRecords) != 1 {
		t.Fatalf("result=%+v", result)
	}
	if result.ChangeRecords[0].Field != "priority" || result.ChangeRecords[0].After != "P1" {
		t.Fatalf("changes=%+v", result.ChangeRecords)
	}
}

func TestAgentActionResultNormalizesLegacyUnixTimestamps(t *testing.T) {
	actionID := "act_1784012171259_28b75e94-eb31-4792-9ff0-50753b727f66"
	row := &model.AuditLogs{Context: `{
		"executionStatus":"succeeded",
		"result":{"id":"req-1","updated_at":1784012171,"nested":{"created_at":1784012171000}},
		"changeRecords":[]
	}`}

	result, err := agentActionResponseFromAudit(row, actionID)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := result.Result.(map[string]any)
	if !ok || stored["updated_at"] != "2026-07-14T06:56:11Z" {
		t.Fatalf("result=%+v", result.Result)
	}
	nested, ok := stored["nested"].(map[string]any)
	if !ok || nested["created_at"] != "2026-07-14T06:56:11Z" {
		t.Fatalf("nested=%+v", stored["nested"])
	}
}

func TestAgentActionResultPreservesStoredInternalError(t *testing.T) {
	const secretMarker = "password=secret SQLSTATE 23505 audit_logs"
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	row := &model.AuditLogs{Context: `{
		"executionStatus":"failed",
		"result":null,
		"error":{"code":"AUDIT_WRITE_FAILED","message":"` + secretMarker + `","details":{"dsn":"` + secretMarker + `"}},
		"changeRecords":[]
	}`}

	result, err := agentActionResponseFromAudit(row, actionID)
	if err != nil {
		t.Fatal(err)
	}
	if result.Error == nil || result.Error.Code != "AUDIT_WRITE_FAILED" || result.Error.Message != secretMarker {
		t.Fatalf("error=%+v", result.Error)
	}
	details, ok := result.Error.Details.(map[string]any)
	if !ok || details["dsn"] != secretMarker {
		t.Fatalf("details=%+v", result.Error.Details)
	}
}

func TestAgentActionResultRejectsMissingOrInvalidExecutionStatus(t *testing.T) {
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000001"
	for _, auditContext := range []string{
		`{"result":{"id":"req-1"}}`,
		`{"executionStatus":"pending","result":{"id":"req-1"}}`,
		`{"executionStatus":"running","result":{"id":"req-1"}}`,
	} {
		if result, err := agentActionResponseFromAudit(&model.AuditLogs{Context: auditContext}, actionID); err == nil {
			t.Fatalf("context=%s result=%+v", auditContext, result)
		}
	}
}
