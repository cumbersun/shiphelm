package dispatcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/config"
	"gateai_aicp/apps/event-consumer/internal/consumer"
	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/realtime"
	"gateai_aicp/apps/event-consumer/internal/topology"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Real topology, SQL projection, outbox claiming and HTTP delivery; only the
// receiving service is a loopback substitute. Temporary tables shadow public
// fixtures and are rolled back; no application subscription is dispatched.
func TestAcceptanceBlindExportDeliveryPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_EXPORT_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated disposable export fixture")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var safe bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_export_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&safe).Error; err != nil || !safe {
		t.Fatal("dedicated export fixture required", err)
	}
	loaded, err := topology.LoadFromDir(filepath.Join("..", "..", "etc", "resources"))
	if err != nil {
		t.Fatal(err)
	}
	for _, reviewer := range []string{"public-owner", "public-pmo"} {
		t.Run(reviewer, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(query string, args ...any) {
				t.Helper()
				if err := tx.Exec(query, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE TEMP TABLE missions(id text,space_id text,mission_no text,title text,description text,priority text,status text,created_by text,updated_by text,created_at timestamptz,updated_at timestamptz,task_type text,private_snapshot text) ON COMMIT DROP;
CREATE TEMP TABLE spaces(id text,name text) ON COMMIT DROP;
CREATE TEMP TABLE mission_business(mission_id text,business_id text,business_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE mission_members(mission_id text,user_id text,member_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE users(id text,username text) ON COMMIT DROP;
CREATE TEMP TABLE business(id text,name text) ON COMMIT DROP;
CREATE TEMP TABLE product_acceptance_selections(requirement_id text,role text,mission_id text,reviewer_id text,frozen_facts jsonb) ON COMMIT DROP;
CREATE TEMP TABLE mission_acceptance_records(mission_id text,reviewer_id text,result text) ON COMMIT DROP;
CREATE TEMP TABLE nexus_outbox(id bigserial primary key,event_id text,request_event_id bigint,event_type text,aggregate_type text,aggregate_id text,object_type text,object_id text,aggregate_version bigint,scope_type text,scope_id text,payload jsonb,payload_hash text,status text,lane text,trace_id text,correlation_id text,occurred_at timestamptz,available_at timestamptz,created_at timestamptz,dispatched_at timestamptz,retry_count int,next_retry_at timestamptz,last_error text) ON COMMIT DROP;`)
			type received struct{ body, eventID, eventType, apiKey, authorization string }
			var mu sync.Mutex
			var requests []received
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil {
					http.Error(w, "read failed", 500)
					return
				}
				mu.Lock()
				defer mu.Unlock()
				requests = append(requests, received{string(body), r.Header.Get("X-Event-ID"), r.Header.Get("X-Event-Type"), r.Header.Get("x-api-key"), r.Header.Get("Authorization")})
				if len(requests) == 1 {
					http.Error(w, "temporary receiver failure", 500)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			}))
			defer endpoint.Close()
			cfg := config.Config{Worker: config.WorkerConfig{Env: "acceptance-export-test"}, Dispatcher: config.DispatcherConfig{WebhookUrl: endpoint.URL, APIKey: "fixture-key", Authorization: "Bearer fixture", TimeoutSec: 2, MaxRetries: 3, BackoffBaseSec: 1, BackfillIntervalMs: 1}}
			// Exercise the production publisher through Redis protocol. The in-memory
			// server is a dependency substitute, not a deployed Redis/SSE service.
			redisServer := miniredis.RunT(t)
			observer := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
			defer observer.Close()
			pubsub := observer.PSubscribe(context.Background(), realtime.ChannelPrefix+"*")
			defer pubsub.Close()
			if _, err := pubsub.Receive(context.Background()); err != nil {
				t.Fatal(err)
			}
			signals := pubsub.Channel()
			cfg.Realtime = realtime.Config{Enabled: true, Addr: redisServer.Addr()}
			pipeline := consumer.New(tx, loaded, cfg)
			delivery := New(tx, cfg)
			ctx := context.Background()
			for _, route := range []struct{ method, path string }{
				{http.MethodGet, "/api/product-acceptance-review/diagnostics"},
				{http.MethodGet, "/api/product-acceptance-review/reviewers"},
				{http.MethodPost, "/api/product-acceptance-review/manual"},
				{http.MethodPut, "/api/product-acceptance-review/selections/hidden/assignee"},
				{http.MethodPut, "/api/product-acceptance-review/missed-schedules/hidden/handling"},
			} {
				if err := pipeline.ProcessEvent(ctx, model.RequestEvent{Method: route.method, Path: route.path, Status: "completed", StatusCode: 200, ResponseBody: `{"data":{"requirementId":"private-requirement","reviewerId":"private-reviewer"}}`}); err != nil {
					t.Fatal(err)
				}
			}
			delivery.dispatchBatch(ctx)
			var count int64
			if err := tx.Table("nexus_outbox").Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			sent := len(requests)
			mu.Unlock()
			if count != 0 || sent != 0 {
				t.Fatalf("unpublished commands exported: outbox=%d HTTP=%d", count, sent)
			}
			select {
			case signal := <-signals:
				t.Fatalf("private command published realtime signal: %+v", signal)
			case <-time.After(50 * time.Millisecond):
			}
			at := time.Now().UTC().Add(-time.Minute)
			exec(`INSERT INTO missions VALUES ('visible','space','TASK-1','产品验收复核','https://codrive.test/requirement/req','P2','pending','system','system',?,?,'acceptance','private-snapshot-marker')`, at, at)
			exec(`INSERT INTO spaces VALUES ('space','公开空间');INSERT INTO business VALUES ('line','业务线');INSERT INTO mission_business VALUES ('visible','line','LEAD',null);INSERT INTO users VALUES ('system','系统'),('secret-leader-marker','未建单Leader');INSERT INTO product_acceptance_selections VALUES ('req','owner','visible','public-reviewer','{}'),('req','leader',null,'secret-leader-marker','{"private":"private-frozen-marker"}');`)
			exec(`INSERT INTO users VALUES (?,'公开经办人');INSERT INTO mission_members VALUES ('visible',?,'OWNER',null);INSERT INTO mission_acceptance_records VALUES ('visible',?,null)`, reviewer, reviewer, reviewer)
			event := model.RequestEvent{ID: 1, Method: http.MethodPatch, Path: "/api/missions/visible", Status: "completed", StatusCode: 200, CompletedAt: at, RequestBody: `{"acceptanceAction":"start","selectionId":"private-selection-marker"}`, ResponseBody: `{"data":{"id":"visible","acceptance":{"unpublishedRole":"secret-leader-marker","snapshot":"private-response-marker"}}}`}
			if err := pipeline.ProcessEvent(ctx, event); err != nil {
				t.Fatal(err)
			}
			if err := pipeline.ProcessRecord(ctx, "mission", map[string]any{"id": "visible", "updated_at": at, "private_snapshot": "private-backfill-marker", "acceptance": map[string]any{"unpublishedRole": "secret-leader-marker"}}, "updated", "backfill"); err != nil {
				t.Fatal(err)
			}
			// PostgreSQL NOW() is fixed at the outer fixture transaction start;
			// make these new test rows due without sleeping or changing production.
			exec(`UPDATE nexus_outbox SET available_at=now()-interval '1 second'`)
			delivery.dispatchBatch(ctx)
			var rows []model.NexusOutbox
			if err := tx.Order("id").Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			if len(rows) != 2 || rows[0].Status != "pending" || rows[0].RetryCount != 1 || rows[1].Status != "dispatched" {
				t.Fatalf("retry state=%+v", rows)
			}
			exec(`UPDATE nexus_outbox SET available_at=now()-interval '1 second',next_retry_at=now()-interval '1 second' WHERE status='pending'`)
			delivery.dispatchBatch(ctx)
			if err := tx.Order("id").Find(&rows).Error; err != nil {
				t.Fatal(err)
			}
			for _, row := range rows {
				if row.Status != "dispatched" || row.DispatchedAt == nil || row.LastError != "" {
					t.Fatalf("delivery not acknowledged: %+v", row)
				}
			}
			mu.Lock()
			captured := append([]received(nil), requests...)
			mu.Unlock()
			if len(captured) != 3 || captured[0].eventID != captured[2].eventID || captured[0].body != captured[2].body || captured[0].eventID == captured[1].eventID {
				t.Fatalf("retry changed identity/payload: %+v", captured)
			}
			for _, request := range captured {
				for _, secret := range []string{"private-", "secret-leader-marker", "frozen_facts", "selectionId", "unpublishedRole"} {
					if strings.Contains(request.body, secret) {
						t.Fatalf("HTTP delivery leaked %q", secret)
					}
				}
				if request.eventType != "mission.updated" || request.eventID == "" || request.apiKey != "fixture-key" || request.authorization != "Bearer fixture" {
					t.Fatal("delivery headers lost")
				}
				var envelope struct {
					Payload map[string]any `json:"payload"`
				}
				if err := json.Unmarshal([]byte(request.body), &envelope); err != nil {
					t.Fatal(err)
				}
				if envelope.Payload["missionId"] != "visible" || envelope.Payload["ownerUserId"] != reviewer || envelope.Payload["ownerName"] != "公开经办人" || envelope.Payload["assigneeUserId"] != reviewer {
					t.Fatalf("public task projection lost: %v", envelope.Payload)
				}
			}
			for i := 0; i < 2; i++ {
				select {
				case signal := <-signals:
					if signal == nil || signal.Channel != realtime.Channel("mission", "visible") {
						t.Fatalf("wrong realtime target: %+v", signal)
					}
					var frame map[string]any
					if err := json.Unmarshal([]byte(signal.Payload), &frame); err != nil {
						t.Fatal(err)
					}
					if len(frame) != 5 || frame["event"] != "mission.updated" || frame["object_type"] != "mission" || frame["object_id"] != "visible" || frame["changed_at"] == "" {
						t.Fatalf("realtime data exceeded signal contract: %v", frame)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("published task realtime signal missing")
				}
			}
			select {
			case signal := <-signals:
				t.Fatalf("unexpected hidden-role or retry realtime signal: %+v", signal)
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}
