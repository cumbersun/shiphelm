package consumer

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func acceptancePrivacyTopology(t *testing.T) *topology.Topology {
	t.Helper()
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}
	return loaded
}

func TestAcceptancePrivateRequestsHaveNoConsumerRoute(t *testing.T) {
	loaded := acceptancePrivacyTopology(t)
	consumer := New(nil, loaded, config.Config{})
	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/product-acceptance-review/diagnostics"},
		{http.MethodGet, "/api/product-acceptance-review/reviewers"},
		{http.MethodPost, "/api/product-acceptance-review/manual"},
		{http.MethodPut, "/api/product-acceptance-review/selections/hidden/assignee"},
		{http.MethodPut, "/api/product-acceptance-review/missed-schedules/hidden/handling"},
	} {
		t.Run(route.path, func(t *testing.T) {
			// Check every resource, as the poller scans each resource separately.
			for name := range loaded.Resources {
				if match := loaded.MatchRouteForResource(name, route.method, route.path); match != nil {
					t.Fatalf("private route matched %s", name)
				}
			}
			// Retry entry also accepts old captured requests. A nil database and
			// outbox make accidental processing fail rather than silently pass.
			if err := consumer.ProcessEvent(context.Background(), model.RequestEvent{Method: route.method, Path: route.path, Status: "completed", StatusCode: 200, ResponseBody: `{"data":{"requirementId":"hidden","reviewerId":"hidden-reviewer"}}`}); err != nil {
				t.Fatal(err)
			}
		})
	}
	for name, cfg := range loaded.Resources {
		if strings.HasPrefix(cfg.Table, "product_acceptance_") || cfg.Table == "mission_acceptance_records" {
			t.Fatalf("private storage registered for export: %s -> %s", name, cfg.Table)
		}
	}
}

func TestAcceptanceMissionExportExcludesUnpublishedRoleAndSnapshot(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("PRODUCT_ACCEPTANCE_READ_TEST_DSN required for isolated projection integration")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatalf("isolated marked database required: %s %v %v", name, marker, err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	// Shadow all public projections with transaction-local tables. No existing
	// domain fixtures or real outbox rows are modified or dispatched.
	schema := `CREATE TEMP TABLE missions(id text,space_id text,mission_no text,title text,description text,priority text,status text,created_by text,updated_by text,created_at timestamptz,updated_at timestamptz,task_type text,private_snapshot text) ON COMMIT DROP;
CREATE TEMP TABLE spaces(id text,name text) ON COMMIT DROP;
CREATE TEMP TABLE mission_business(mission_id text,business_id text,business_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE mission_members(mission_id text,user_id text,member_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE users(id text,username text) ON COMMIT DROP;
CREATE TEMP TABLE business(id text,name text) ON COMMIT DROP;
CREATE TEMP TABLE product_acceptance_selections(requirement_id text,role text,mission_id text,reviewer_id text,frozen_facts jsonb) ON COMMIT DROP;
CREATE TEMP TABLE mission_acceptance_records(mission_id text,reviewer_id text,result text) ON COMMIT DROP;
CREATE TEMP TABLE nexus_outbox(id bigserial primary key,event_id text,request_event_id bigint,event_type text,aggregate_type text,aggregate_id text,object_type text,object_id text,aggregate_version bigint,scope_type text,scope_id text,payload jsonb,payload_hash text,status text,lane text,trace_id text,correlation_id text,occurred_at timestamptz,available_at timestamptz,created_at timestamptz,dispatched_at timestamptz,retry_count int,next_retry_at timestamptz,last_error text) ON COMMIT DROP;`
	if err := tx.Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 6, 9, 0, 0, 0, time.UTC)
	exec := func(query string, args ...any) {
		t.Helper()
		if err := tx.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO missions VALUES ('visible','space','TASK-1','产品验收复核','https://codrive.test/requirement/req','P2','pending','system','system',?,?,'acceptance','private-snapshot-marker')`, at, at)
	exec(`INSERT INTO spaces VALUES ('space','公开空间');INSERT INTO users VALUES ('system','系统'),('owner','公开Owner'),('secret-leader-marker','未建单Leader');INSERT INTO business VALUES ('line','业务线');INSERT INTO mission_business VALUES ('visible','line','LEAD',null);INSERT INTO mission_members VALUES ('visible','owner','OWNER',null);INSERT INTO mission_acceptance_records VALUES ('visible','owner','passed');INSERT INTO product_acceptance_selections VALUES ('req','owner','visible','owner','{}'),('req','leader',null,'secret-leader-marker','{"private":"private-frozen-marker"}');`)
	consumer := New(tx, acceptancePrivacyTopology(t), config.Config{Worker: config.WorkerConfig{Env: "acceptance-test"}})
	event := model.RequestEvent{ID: 1, Method: http.MethodPatch, Path: "/api/missions/visible", Status: "completed", StatusCode: 200, CompletedAt: at, RequestBody: `{"acceptanceAction":"start","selectionId":"private-selection-marker"}`, ResponseBody: `{"data":{"id":"visible","acceptance":{"unpublishedRole":"secret-leader-marker","snapshot":"private-response-marker"},"privateMetadata":"private-metadata-marker"}}`}
	if err := consumer.ProcessEvent(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if err := consumer.ProcessRecord(context.Background(), "mission", map[string]any{"id": "visible", "updated_at": at, "private_snapshot": "private-backfill-marker", "acceptance": map[string]any{"unpublishedRole": "secret-leader-marker"}}, "updated", "backfill"); err != nil {
		t.Fatal(err)
	}
	var outbox []model.NexusOutbox
	if err := tx.Order("id").Find(&outbox).Error; err != nil {
		t.Fatal(err)
	}
	if len(outbox) != 2 {
		t.Fatalf("expected request and backfill exports, got %d", len(outbox))
	}
	for _, row := range outbox {
		for _, secret := range []string{"secret-leader-marker", "private-", "frozen_facts", "selectionId", "unpublishedRole"} {
			if strings.Contains(row.Payload, secret) {
				t.Fatalf("%s leaked %q: %s", row.Lane, secret, row.Payload)
			}
		}
		var envelope eventEnvelope
		if err := json.Unmarshal([]byte(row.Payload), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Payload["ownerUserId"] != "owner" || envelope.Payload["assigneeUserId"] != "owner" || envelope.Payload["missionId"] != "visible" || envelope.Payload["title"] != "产品验收复核" || envelope.Payload["ownerName"] != "公开Owner" {
			t.Fatalf("public task projection lost: %s", row.Payload)
		}
		if row.AggregateID != "visible" || row.ObjectType != "mission" || row.EventType != "mission.updated" {
			t.Fatalf("wrong export identity: %+v", row)
		}
	}
}
