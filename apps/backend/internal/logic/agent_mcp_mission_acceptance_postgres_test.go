package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAcceptanceAgentMissionAtomicAuditPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_AGENT_ACT_TEST_DSN")
	if dsn == "" {
		t.Skip("requires cloned isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL AND current_database() LIKE 'product_acceptance_agent_act_%'`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("dedicated acceptance fixture missing", err)
	}
	for _, q := range []string{
		`ALTER TABLE users ADD COLUMN IF NOT EXISTS username text,ADD COLUMN IF NOT EXISTS user_key text,ADD COLUMN IF NOT EXISTS avatar_url text,ADD COLUMN IF NOT EXISTS department text,ADD COLUMN IF NOT EXISTS last_login_at timestamptz,ADD COLUMN IF NOT EXISTS created_at timestamptz,ADD COLUMN IF NOT EXISTS updated_at timestamptz,ADD COLUMN IF NOT EXISTS created_by uuid,ADD COLUMN IF NOT EXISTS updated_by uuid,ADD COLUMN IF NOT EXISTS extra jsonb`,
		`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`,
		`CREATE TABLE audit_logs(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),resource_type text,resource_id uuid,action_type text,actor_id uuid,actor_name text,actor_ip text,prev_state jsonb,context jsonb,created_at timestamptz)`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	var record productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner' AND m.status='pending' AND result IS NULL").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	initialVersion := int64(1) // Compatibility request value, no database counter.
	service := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(gosql.NewSqlConnFromDB(raw)), db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	l := NewAgentMCPLogic(ctx, service)
	request := func(action string, mv, rv int64, key string, extra map[string]any) *types.AgentWriteRequest {
		args := map[string]any{"mission_id": record.MissionID, "action": action, "expected_mission_version": mv, "expected_result_version": rv}
		for k, v := range extra {
			args[k] = v
		}
		body, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		return &types.AgentWriteRequest{Arguments: body, MCPContext: types.AgentMCPContext{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), SourceApp: "agent-mcp", RequestID: "acceptance-test", MCPTool: "codrive.mission.act", IdempotencyKey: key}}
	}
	count := func(table string) int64 {
		var n int64
		if err := db.Table(table).Count(&n).Error; err != nil {
			t.Fatal(err)
		}
		return n
	}
	baselineOutbox := count("activity_outbox")
	// Failing the success audit must roll back result, history, receipt and event.
	if err := db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT reject_success_audit CHECK(context->>'executionStatus'<>'succeeded')`).Error; err != nil {
		t.Fatal(err)
	}
	failed := request("save_result", initialVersion, 0, "audit-rejected", map[string]any{"result": "passed"})
	if _, err := l.ActOnMission(record.MissionID, failed); !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("missing audit failure: %v", err)
	}
	var stored productacceptance.Record
	if err := db.Where("mission_id=?", record.MissionID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	var failedHistory int64
	if err := db.Table("product_acceptance_action_receipts").Where("mission_id=? AND receipt_scope=?", record.MissionID, "result_history").Count(&failedHistory).Error; err != nil {
		t.Fatal(err)
	}
	if failedHistory != 0 {
		t.Fatal("result history escaped rejected audit")
	}
	if stored.Result != nil || stored.ResultVersion != 0 || count("activity_outbox") != baselineOutbox {
		t.Fatal("business write escaped rejected audit")
	}
	var receipts int64
	db.Table("product_acceptance_action_receipts").Where("mission_id=? AND idempotency_key=?", record.MissionID, "agent:audit-rejected").Count(&receipts)
	if receipts != 0 {
		t.Fatal("receipt escaped rollback")
	}
	if err := db.Exec(`ALTER TABLE audit_logs DROP CONSTRAINT reject_success_audit`).Error; err != nil {
		t.Fatal(err)
	}
	req := request("save_result", initialVersion, 0, "result-saved", map[string]any{"result": "passed"})
	response, err := l.ActOnMission(record.MissionID, req)
	if err != nil {
		t.Fatal(err)
	}
	result := response.Result.(types.AgentMissionActResult)
	if !response.OK || result.ResultVersion != 1 || result.Status != "completed" {
		t.Fatalf("result did not atomically complete: %+v", result)
	}
	outboxAfter := count("activity_outbox")
	retry := *req
	retry.MCPContext.ActionID = fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
	if _, err := l.ActOnMission(record.MissionID, &retry); err != nil || count("activity_outbox") != outboxAfter {
		t.Fatalf("retry duplicated event: %v", err)
	}
	// Another actor cannot use a prior successful audit to bypass domain authority.
	stranger := context.WithValue(ctx, ctxkey.UserIDKey, uuid.NewString())
	if _, err := NewAgentMCPLogic(stranger, service).ActOnMission(record.MissionID, &retry); !errors.Is(err, productacceptance.ErrForbidden) {
		t.Fatalf("other actor replayed successful write: %v", err)
	}
	if _, err := l.ActOnMission(record.MissionID, request("save_result", initialVersion, 0, "stale-result", map[string]any{"result": "failed"})); !errors.Is(err, productacceptance.ErrConflict) {
		t.Fatalf("stale result version not detected: %v", err)
	}
	// Current master saves a result and completes atomically; completed results
	// remain editable. The adapter must preserve that native contract.
	changedResult, err := l.ActOnMission(record.MissionID, request("save_result", initialVersion, 1, "completed-edit", map[string]any{"result": "failed"}))
	if err != nil || changedResult.Result.(types.AgentMissionActResult).ResultVersion != 2 || changedResult.Result.(types.AgentMissionActResult).Status != "completed" {
		t.Fatalf("completed result edit lost native contract: %v", err)
	}

	if _, err := l.ActOnMission(record.MissionID, request("reopen", initialVersion+1, 2, "reopen", map[string]any{"reason": "补充复核"})); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ActOnMission(record.MissionID, request("start", initialVersion+2, 2, "start", nil)); err != nil {
		t.Fatal(err)
	}
	next := uuid.NewString()
	if err := db.Exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, next).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := l.ActOnMission(record.MissionID, request("assign_reviewer", initialVersion+3, 2, "assign", map[string]any{"reason": "调整复核人", "new_reviewer_id": next})); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ActOnMission(record.MissionID, &retry); !errors.Is(err, productacceptance.ErrForbidden) {
		t.Fatalf("prior receipt bypassed transfer: %v", err)
	}
	if _, err := l.ActOnMission(record.MissionID, request("cancel", initialVersion+4, 2, "cancel", map[string]any{"reason": "暂停复核"})); err != nil {
		t.Fatal(err)
	}
	if _, err := l.ActOnMission(record.MissionID, request("restore", initialVersion+5, 2, "restore", map[string]any{"reason": "恢复原任务"})); err != nil {
		t.Fatal(err)
	}

	var payloads []struct{ Context string }
	if err := db.Table("audit_logs").Select("context::text").Where("action_type IN ('AGENT_MISSION_RESULT','AGENT_MISSION_ACTION') AND resource_id=?", record.MissionID).Find(&payloads).Error; err != nil {
		t.Fatal(err)
	}
	for _, p := range payloads {
		if strings.Contains(p.Context, "requirementChangeProjection") || strings.Contains(p.Context, "frozen_facts") {
			t.Fatal("private/source projection in Mission audit")
		}
	}
	var source []struct{ EventPayload []byte }
	if err := db.Table("activity_outbox").Find(&source).Error; err != nil {
		t.Fatal(err)
	}
	events := map[string]int{}
	for _, row := range source {
		var command CreateActivityEventCommand
		if err := json.Unmarshal(row.EventPayload, &command); err != nil {
			t.Fatal(err)
		}
		if command.ObjectType == "requirement" {
			events[command.EventType]++
		}
	}
	if events["product_acceptance.result_confirmed"] != 1 || events["product_acceptance.task_completed"] != 1 || events["product_acceptance.result_changed"] != 1 || len(events) != 3 {
		t.Fatalf("wrong source events: %+v", events)
	}
}
