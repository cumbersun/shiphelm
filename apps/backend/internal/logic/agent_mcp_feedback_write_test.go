package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestV3FeedbackWritePostgresNativeTransactionAudit(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Exec(`ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS actor_name text, ADD COLUMN IF NOT EXISTS actor_ip text;`).Error)
	actor, space, id := uuid.NewString(), uuid.NewString(), uuid.NewString()
	must(db.Exec("INSERT INTO spaces(id) VALUES(?)", space).Error)
	must(db.Exec("INSERT INTO users(id,username) VALUES(?,'actor')", actor).Error)
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	sqlDB, _ := db.DB()
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "original", CreatedBy: actor, UpdatedBy: actor}
	must(db.Transaction(func(tx *gorm.DB) error { return repo.NewFeedbackRepository(tx).Create(context.Background(), row) }))
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	l := NewAgentMCPLogic(ctx, service)
	request := func(title string, version int64, key string) *types.AgentWriteRequest {
		b, _ := json.Marshal(map[string]any{"feedback_id": id, "expected_version": version, "fields": map[string]any{"title": title}})
		return &types.AgentWriteRequest{Arguments: b, MCPContext: types.AgentMCPContext{MCPTool: "codrive.feedback.save", SourceApp: "agent-mcp", ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), RequestID: uuid.NewString(), IdempotencyKey: key}}
	}
	first, e := l.WriteAgentFeedback(id, "save", request("updated", row.Version, "save-"+id))
	must(e)
	if first.Result.(map[string]any)["id"] != id {
		t.Fatal("wrong ticket receipt")
	}

	replay, e := l.WriteAgentFeedback(id, "save", request("updated", row.Version, "save-"+id))
	must(e)
	if replay.Result.(map[string]any)["idempotent_replay"] != true {
		t.Fatal("native replay was not marked")
	}

	outsider := uuid.NewString()
	must(db.Exec("INSERT INTO users(id,username) VALUES(?,'outsider')", outsider).Error)
	foreign := NewAgentMCPLogic(context.WithValue(ctx, ctxkey.UserIDKey, outsider), service)
	_, denied := foreign.WriteAgentFeedback(id, "save", request("probe", 999, "probe-"+id))
	if !errors.Is(denied, ErrFeedbackReadDenied) {
		t.Fatalf("version revealed before authorization: %v", denied)
	}
	_, e = l.WriteAgentFeedback(id, "save", request("stale", row.Version, "stale-"+id))
	var conflict *FeedbackVersionConflictError
	if !errors.As(e, &conflict) {
		t.Fatal("stale version accepted", e)
	}
	current, e := service.FeedbackRepo.FindOne(context.Background(), id)
	must(e)
	must(db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT req6943_feedback_audit_fail CHECK(action_type <> 'AGENT_FEEDBACK_SAVE') NOT VALID`).Error)
	defer db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS req6943_feedback_audit_fail")
	_, e = l.WriteAgentFeedback(id, "save", request("rollback", current.Version, "rollback-"+id))
	if e == nil {
		t.Fatal("audit failure accepted")
	}
	after, e := service.FeedbackRepo.FindOne(context.Background(), id)
	must(e)
	if after.Title != "updated" || after.Version != current.Version {
		t.Fatal("native mutation escaped Agent audit transaction")
	}
}

func TestFeedbackStatisticsReportsCommittedFieldsAndCreatedBug(t *testing.T) {
	row := &repo.FeedbackTicketRecord{ID: "feedback", Title: "更新后的反馈", FeedbackNo: "FB-1"}
	receipt := repo.FeedbackMutationReceipt{BugID: "bug"}
	effects := feedbackStatisticsEffects(row, receipt, "create_bug", []ActivityFieldChange{{Field: "title", OldValue: "旧", NewValue: "新"}, {Field: "description", OldValue: "秘密正文", NewValue: "其他正文"}})
	if len(effects) != 2 || effects[0].Number != "FB-1" || len(effects[0].Fields) != 2 || effects[0].Fields[1].After != nil || effects[1].Type != "BUG" || effects[1].ID != "bug" {
		t.Fatal(effects)
	}
}
