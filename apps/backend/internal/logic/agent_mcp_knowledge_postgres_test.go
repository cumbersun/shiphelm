package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/nexus"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

func TestV4KnowledgePostgresPerItemDedupeAndFailedOnlyRetry(t *testing.T) {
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
		t.Fatal(name)
	}
	migration, e := os.ReadFile("../../sql/migrations/add_agent_external_operations.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(string(migration)).Error; e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	calls := map[string]int{}
	wiki := "test-" + uuid.NewString()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/integration/material-import-jobs" || r.Method != "POST" {
			t.Errorf("unexpected %s", r.URL.Path)
			http.Error(w, "bad", 400)
			return
		}
		var a map[string]any
		if json.NewDecoder(r.Body).Decode(&a) != nil || a["wikiId"] != wiki || a["scopeType"] != "wiki" || a["scopeId"] != wiki || a["workspaceId"] != nil || a["spaceId"] != nil {
			t.Error("native wire shape")
			return
		}
		url, _ := a["sourceUrl"].(string)
		mu.Lock()
		calls[url]++
		n := calls[url]
		mu.Unlock()
		status := "succeeded"
		switch url {
		case "https://example.com/fail":
			if n == 1 {
				status = "failed"
			}
		case "https://example.com/processing":
			status = "queued"
		case "https://example.com/unknown":
			http.Error(w, "interrupted", 500)
			return
		case "https://example.com/forbidden":
			http.Error(w, "private-upstream-auth-body", 403)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"job": map[string]any{"id": "job-1", "wikiId": wiki, "scopeType": "wiki", "scopeId": wiki, "status": status, "materialId": "mat-1"}})
	}))
	defer server.Close()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, uuid.NewString())
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
	service := &svc.ServiceContext{DefaultDB: db, NexusClient: nexus.NewClient(nexus.Config{BaseURL: server.URL})}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(sqlDB)), db)
	l := NewAgentMCPLogic(ctx, service)
	request := func(items []agentMaterialSource) *types.AgentWriteRequest {
		raw, _ := json.Marshal(agentMaterialArguments{WikiID: wiki, Items: items})
		return &types.AgentWriteRequest{Arguments: raw, MCPContext: types.AgentMCPContext{MCPTool: "codrive.knowledge.material.save", SourceApp: "agent-mcp", ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), RequestID: uuid.NewString(), IdempotencyKey: uuid.NewString()}}
	}
	sources := []agentMaterialSource{{URL: "HTTPS://Example.COM/ok#fragment"}, {URL: "https://example.com/fail"}, {URL: "https://example.com/processing"}, {URL: "https://example.com/unknown"}}
	response, e := l.SaveAgentKnowledgeMaterials(wiki, request(sources))
	if e != nil {
		t.Fatal(e)
	}
	result := response.Result.(map[string]any)
	for _, state := range []string{"succeeded", "failed", "processing", "unknown"} {
		if result[state] != 1 {
			t.Fatal(state, result)
		}
	}
	if result["all_ready"] != false {
		t.Fatal(result)
	}
	if _, e = l.SaveAgentKnowledgeMaterials(wiki, request(sources)); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	for u, n := range calls {
		if n != 1 {
			t.Fatalf("batch replayed %s %d", u, n)
		}
	}
	mu.Unlock()
	failed := []agentMaterialSource{{URL: "https://example.com/fail", RetryAttempt: 1}}
	if _, e = l.SaveAgentKnowledgeMaterials(wiki, request(failed)); e != nil {
		t.Fatal(e)
	}
	if _, e = l.SaveAgentKnowledgeMaterials(wiki, request(failed)); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	if calls[failed[0].URL] != 2 || calls[sources[3].URL] != 1 {
		t.Fatal(calls)
	}
	mu.Unlock()
	rejected, e := l.SaveAgentKnowledgeMaterials(wiki, request([]agentMaterialSource{{URL: "https://example.com/forbidden"}}))
	if e != nil {
		t.Fatal(e)
	}
	rejectedResult := rejected.Result.(map[string]any)
	if rejectedResult["failed"] != 1 || rejectedResult["unknown"] != 0 || rejectedResult["all_ready"] != false {
		t.Fatal("explicit credential rejection reported unknown or ready", rejectedResult)
	}
	if _, e = l.SaveAgentKnowledgeMaterials(wiki, request([]agentMaterialSource{{URL: "https://example.com/unknown", RetryAttempt: 1}})); e != nil {
		t.Fatal(e)
	}
	mu.Lock()
	if calls["https://example.com/forbidden"] != 1 || calls["https://example.com/unknown"] != 1 {
		t.Fatal("unknown or rejected item replayed without authorized failed retry")
	}
	mu.Unlock()
	// Loss of the permission dependency fails before a remote request or dedupe lookup.
	service.DefaultDB = nil
	if _, e = l.SaveAgentKnowledgeMaterials(wiki, request(failed)); e == nil {
		t.Fatal("permission dependency missing accepted")
	}
}
