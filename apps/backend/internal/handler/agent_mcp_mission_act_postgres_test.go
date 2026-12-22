package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Uses the isolated fixture prepared by the logic atomic-audit test. Identity
// is injected at the HTTP-handler boundary; this does not replace real login/RBAC.
func TestAcceptanceAgentMissionHTTPPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_AGENT_ACT_TEST_DSN")
	if dsn == "" {
		t.Skip("requires prepared isolated Agent acceptance fixture")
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
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL AND to_regclass('public.audit_logs') IS NOT NULL AND current_database() LIKE 'product_acceptance_agent_act_%'`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("prepared isolated fixture missing", err)
	}
	var record productacceptance.Record
	if err := db.Joins("JOIN missions m ON m.id=mission_acceptance_records.mission_id").Where("m.title LIKE '%REQ-PREPARED%' AND role='owner' AND m.status='pending' AND assignment_state='assigned'").Take(&record).Error; err != nil {
		t.Fatal(err)
	}
	mv := int64(1) // Legacy parameter is optional and ignored; result version still conflicts.
	service := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(gosql.NewSqlConnFromDB(raw)), db)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, record.ReviewerID)
	// No administrator or business permission is injected. The actual current
	// OWNER membership must authorize this already-published Mission.
	call := func(expected int64) *httptest.ResponseRecorder {
		args := types.AgentMissionActArguments{MissionID: record.MissionID, Action: "save_result", ExpectedMissionVersion: &expected, ExpectedResultVersion: &record.ResultVersion}
		value := "failed"
		if record.Result != nil && *record.Result == productacceptance.Failed {
			value = "passed"
		}
		args.Result = &value
		encoded, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		request := types.AgentWriteRequest{Arguments: encoded, MCPContext: types.AgentMCPContext{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), MCPTool: "codrive.mission.act", SourceApp: "agent-mcp", RequestID: "http-test", IdempotencyKey: "http-" + uuid.NewString()}}
		body, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		r := pathvar.WithVars(httptest.NewRequest("POST", "/api/agent/missions/"+record.MissionID+"/acceptance/result", strings.NewReader(string(body))).WithContext(ctx), map[string]string{"id": record.MissionID})
		w := httptest.NewRecorder()
		SaveAgentMissionResultHandler(service)(w, r)
		return w
	}
	w := call(mv)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"action":"save_result"`) || !strings.Contains(w.Body.String(), `"ok":true`) || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("HTTP write failed: %d %s", w.Code, w.Body.String())
	}
	w = call(mv - 1)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "OBJECT_VERSION_CONFLICT") {
		t.Fatalf("HTTP conflict lost: %d %s", w.Code, w.Body.String())
	}
}
