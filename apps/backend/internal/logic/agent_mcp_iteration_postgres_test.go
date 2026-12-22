package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"testing"
	"time"
)

func TestV3IterationPostgresPreviewBatchVersionAudit(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires req6943_test")
	}
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		t.Fatal(e)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	var name string
	db.Raw("SELECT current_database()").Scan(&name)
	if name != "req6943_test" {
		t.Fatal("dedicated DB required")
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.AutoMigrate(&model.Iteration{}, &model.IterationCalendar{}))
	actor := uuid.NewString()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	service := &svc.ServiceContext{DefaultDB: db}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	l := NewAgentMCPLogic(ctx, service)
	request := func(args any, key string) *types.AgentWriteRequest {
		b, _ := json.Marshal(args)
		return &types.AgentWriteRequest{Arguments: b, MCPContext: types.AgentMCPContext{MCPTool: "codrive.iteration.save", SourceApp: "agent-mcp", ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), RequestID: uuid.NewString(), IdempotencyKey: key}}
	}
	previewReq := &types.IterationCalendarPreviewRequest{Type: "week", StartDate: "2037-01-05", Count: 2}
	preview, e := l.PreviewAgentIterations(previewReq)
	must(e)
	if len(preview.Items) != 2 {
		t.Fatal("preview missing items")
	}
	var before int64
	must(db.Model(&model.Iteration{}).Count(&before).Error)
	result, e := l.SaveAgentIteration("", request(map[string]any{"preview_request": previewReq, "preview_token": preview.PreviewToken, "items": preview.Items}, "batch-"+actor))
	must(e)
	items := result.Result.(map[string]any)["items"].([]types.IterationCalendarItem)
	for _, v := range items {
		defer db.Exec("DELETE FROM iteration_calendars WHERE iteration_id=?", v.Iteration.ID)
		defer db.Exec("DELETE FROM iterations WHERE id=?", v.Iteration.ID)
	}
	var after int64
	must(db.Model(&model.Iteration{}).Count(&after).Error)
	if after-before != 2 {
		t.Fatal("batch count wrong")
	}
	id := items[0].Iteration.ID
	listed, e := l.ListIterations(&types.AgentIterationListRequest{ID: id, IncludePhases: true})
	must(e)
	version := listed.Iterations[0].Version
	if version == "" || len(listed.Iterations[0].Phases) == 0 {
		t.Fatal("version/phase contract missing")
	}
	_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": "stale", "fields": map[string]any{"sequence": 100}}, "stale-"+actor))
	if !errors.Is(e, ErrObjectVersionConflict) {
		t.Fatal("stale accepted", e)
	}
	must(db.Exec(`ALTER TABLE audit_logs ADD CONSTRAINT req6943_iteration_audit_fail CHECK(action_type <> 'AGENT_ITERATION_UPDATE') NOT VALID`).Error)
	defer db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT IF EXISTS req6943_iteration_audit_fail")
	_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": version, "fields": map[string]any{"sequence": 100}}, "rollback-"+actor))
	if e == nil {
		t.Fatal("audit failure ignored")
	}
	current, e := l.ListIterations(&types.AgentIterationListRequest{ID: id})
	must(e)
	if current.Iterations[0].Version != version {
		t.Fatal("iteration escaped audit rollback")
	}
	must(db.Exec("ALTER TABLE audit_logs DROP CONSTRAINT req6943_iteration_audit_fail").Error)
	_, e = l.SaveAgentIteration("", request(map[string]any{"preview_request": previewReq, "preview_token": preview.PreviewToken, "items": preview.Items}, "changed-"+actor))
	if !errors.Is(e, ErrObjectVersionConflict) {
		t.Fatal("changed preview accepted", e)
	}
	// MCP phases are partial updates: a manual flag alone preserves both
	// dates, other phases and all iteration fields. Native Patch needs dates.
	current, e = l.ListIterations(&types.AgentIterationListRequest{ID: id, IncludePhases: true})
	must(e)
	beforePhase := current.Iterations[0].Phases[0]
	beforeIteration := current.Iterations[0]
	manual := true
	_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": beforeIteration.Version, "phases": []types.IterationCalendarPatchPhase{{Key: beforePhase.Key, IsManual: &manual}}}, "phase-partial-"+actor), true)
	must(e)
	current, e = l.ListIterations(&types.AgentIterationListRequest{ID: id, IncludePhases: true})
	must(e)
	afterIteration := current.Iterations[0]
	if len(afterIteration.Phases) != len(beforeIteration.Phases) || afterIteration.StartDate != beforeIteration.StartDate || afterIteration.EndDate != beforeIteration.EndDate || afterIteration.Sequence != beforeIteration.Sequence {
		t.Fatal("partial phase save changed omitted iteration fields")
	}
	for i, phase := range afterIteration.Phases {
		if phase.StartDate != beforeIteration.Phases[i].StartDate || phase.EndDate != beforeIteration.Phases[i].EndDate {
			t.Fatal("partial phase save changed omitted dates")
		}
		if phase.Key == beforePhase.Key {
			b, _ := json.Marshal(phase)
			var wire map[string]any
			must(json.Unmarshal(b, &wire))
			if wire["is_manual"] != true {
				t.Fatal("phase read-back omitted the saved manual flag")
			}
		}
	}
	// False is a real update, and a subsequent date-only patch keeps false.
	manual = false
	_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": afterIteration.Version, "phases": []types.IterationCalendarPatchPhase{{Key: beforePhase.Key, IsManual: &manual}}}, "phase-false-"+actor), true)
	must(e)
	current, e = l.ListIterations(&types.AgentIterationListRequest{ID: id, IncludePhases: true})
	must(e)
	_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": current.Iterations[0].Version, "phases": []types.IterationCalendarPatchPhase{{Key: beforePhase.Key, EndDate: beforePhase.EndDate}}}, "phase-date-only-"+actor), true)
	must(e)
	current, e = l.ListIterations(&types.AgentIterationListRequest{ID: id, IncludePhases: true})
	must(e)
	afterIteration = current.Iterations[0]
	for _, phase := range afterIteration.Phases {
		if phase.Key == beforePhase.Key && phase.IsManual {
			t.Fatal("date-only patch reset omitted false manual flag")
		}
	}
	for i, phases := range [][]types.IterationCalendarPatchPhase{
		{{Key: "missing", IsManual: &manual}},
		{{Key: beforePhase.Key, IsManual: &manual}, {Key: beforePhase.Key, IsManual: &manual}},
		{{Key: beforePhase.Key, StartDate: "invalid"}},
	} {
		_, e = l.SaveAgentIteration(id, request(map[string]any{"id": id, "expected_version": afterIteration.Version, "phases": phases}, fmt.Sprintf("phase-invalid-%d-%s", i, actor)), true)
		if !errors.Is(e, ErrAgentValidation) {
			t.Fatalf("invalid partial phase must be validation rejection: %v", e)
		}
	}
	t.Log("real calendar preview, native batch transaction, same-snapshot list version, stale preview and audit rollback verified")
}
