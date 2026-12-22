// @owner Jory — REQ-6943: Mongo/Nexus references remain traceable with UUID audit columns.
package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestExternalResourceAuditPostgresUUIDColumn(t *testing.T) {
	dsn := os.Getenv("AGENT_MISSION_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated req6943_test")
	}
	root, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	rawRoot, _ := root.DB()
	defer rawRoot.Close()
	var name string
	if err := root.Raw("SELECT current_database()").Scan(&name).Error; err != nil || name != "req6943_test" {
		t.Fatal("isolated database required", err)
	}
	database := "req6943_external_" + strings.ReplaceAll(uuid.NewString(), "-", "") + "_test"
	if err := root.Exec("CREATE DATABASE " + database).Error; err != nil {
		t.Fatal(err)
	}
	defer root.Exec("DROP DATABASE " + database)
	testDSN := dsn + " dbname=" + database
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, e := url.Parse(dsn)
		if e != nil {
			t.Fatal(e)
		}
		u.Path = "/" + database
		testDSN = u.String()
	}
	db, err := gorm.Open(postgres.Open(testDSN), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := db.DB()
	defer raw.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(db.Exec(`CREATE TABLE audit_logs(id uuid PRIMARY KEY DEFAULT gen_random_uuid(),resource_type text,resource_id uuid,action_type text,actor_id uuid,actor_name text,actor_ip text,prev_state jsonb,context jsonb,created_at timestamptz)`).Error)
	migration, err := os.ReadFile("../../sql/migrations/add_agent_external_operations.sql")
	must(err)
	must(db.Exec(string(migration)).Error)
	actor := uuid.NewString()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	service := &svc.ServiceContext{DefaultDB: db}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(sqlx.NewSqlConnFromDB(raw)), db)
	l := NewAgentMCPLogic(ctx, service)
	for _, resource := range []struct{ kind, id string }{{"TOPIC", "top_saved"}, {"TOPIC", "doc_saved"}, {"KNOWLEDGE", "wiki_saved"}} {
		t.Run(resource.id, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			meta := AgentAuditMeta{ActionID: fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString()), Tool: "codrive.topic.save", Intent: "topic.save", ResourceType: resource.kind, ResourceID: resource.id, ActionType: "AGENT_TOPIC_UPDATE", IdempotencyKey: resource.id}
			calls := 0
			execute := func(op string) (agentExternalOutcome, error) {
				calls++
				return agentExternalOutcome{State: "succeeded", Result: map[string]any{"id": resource.id}}, nil
			}
			response, err := l.agentExternalOperation(meta, actor, resource.id, resource.id, "fp", 0, execute, nil)
			must(err)
			if !response.OK || calls != 1 {
				t.Fatal("external write did not commit exactly once", response, calls)
			}
			stored, err := l.GetActionResult(meta.ActionID)
			must(err)
			if !stored.OK {
				t.Fatal("missing successful action receipt")
			}
			var audits []struct {
				ResourceID *string
				Context    string
			}
			must(db.Raw("SELECT resource_id::text,context::text FROM audit_logs WHERE context->>'actionId'=?", meta.ActionID).Scan(&audits).Error)
			if len(audits) != 2 {
				t.Fatalf("intent/final audit count=%d", len(audits))
			}
			for _, a := range audits {
				var c map[string]any
				must(json.Unmarshal([]byte(a.Context), &c))
				if a.ResourceID != nil || c["externalResourceId"] != resource.id {
					t.Fatal("external reference lost or put in UUID column", a)
				}
			}
			meta.ActionID = fmt.Sprintf("act_%d_%s", time.Now().UnixMilli(), uuid.NewString())
			replay, err := l.agentExternalOperation(meta, actor, resource.id, resource.id, "fp", 0, execute, nil)
			must(err)
			if !replay.OK || calls != 1 {
				t.Fatal("external write repeated")
			}
		})
	}
}
