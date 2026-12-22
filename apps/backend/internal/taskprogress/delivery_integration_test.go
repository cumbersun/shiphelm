package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// This opt-in test uses only connection-local temporary tables created from
// the real migration. It never changes application tables in the target DB.
func TestCompensationPostgresIntegration(t *testing.T) {
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("TASK_PROGRESS_POSTGRES_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, statement := range []string{"SET search_path TO pg_temp", "CREATE TEMP TABLE work_items (id UUID PRIMARY KEY)"} {
		if err := db.WithContext(ctx).Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	migration, err := os.ReadFile("../../sql/migrations/add_task_progress_engine.sql")
	if err != nil {
		t.Fatal(err)
	}
	schema := strings.ReplaceAll(string(migration), "public.", "")
	schema = strings.ReplaceAll(schema, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE IF NOT EXISTS")
	schema = strings.ReplaceAll(strings.ReplaceAll(schema, "BEGIN;", ""), "COMMIT;", "")
	if err := db.WithContext(ctx).Exec(schema).Error; err != nil {
		t.Fatal(err)
	}
	workID, spaceID, resultID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	if err := db.WithContext(ctx).Exec("INSERT INTO work_items(id) VALUES (?::uuid)", workID).Error; err != nil {
		t.Fatal(err)
	}

	publisher := &triggerPublisherFake{}
	trigger := NewTriggerWorker(db, publisher, time.Second)
	event := triggerEvent{EventID: uuid.NewString(), EventType: "WORK_ITEM_PROGRESS_TRIGGERED", SchemaVersion: 1, OccurredAt: time.Now().UTC(), WorkspaceID: spaceID, WorkItemID: workID, TriggerType: TriggerWorkItemFieldChanged, Operation: "NONE", ChangedFields: []string{"STATUS"}}
	payload, _ := json.Marshal(event)
	row := triggerOutboxRow{ID: event.EventID, WorkspaceID: spaceID, WorkItemID: workID, Payload: payload}
	for i := 0; i < 2; i++ {
		if err := trigger.storeFailure(ctx, row, errors.New("kafka unavailable")); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := db.Table("task_progress_trigger_outbox").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("duplicate failure count=%d err=%v", count, err)
	}
	if err := trigger.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("task_progress_trigger_outbox").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("successful retry count=%d err=%v", count, err)
	}
	var retried triggerEvent
	if err := json.Unmarshal(publisher.payload, &retried); err != nil {
		t.Fatal(err)
	}
	if retried.EventID != event.EventID || retried.WorkItemID != workID || retried.Operation != "NONE" || len(retried.ChangedFields) != 1 || retried.ChangedFields[0] != "STATUS" || publisher.key != spaceID+":"+workID {
		t.Fatal("retry changed original Kafka message")
	}

	if err := db.WithContext(ctx).Exec(`INSERT INTO task_progress_result_history
		(id,workspace_id,work_item_id,calculation_id,request_hash,engine_generation,context_fetched_at,
		trigger_type,rule_version,result_json,ai_plugin_status,context_completeness,should_write_abee_comment,
		abee_comment_reason,semantic_hash,evaluated_at)
		VALUES (?::uuid,?::uuid,?::uuid,'calc-1','hash-1',1,NOW(),'WORK_ITEM_COMMENT_CHANGED','v1','{}','SUCCEEDED','COMPLETE',TRUE,'COMMENT_CHANGED','hash-1',NOW())`, resultID, spaceID, workID).Error; err != nil {
		t.Fatal(err)
	}
	abee := NewAbeeWorker(db, nil)
	store := &abeeStoreFake{}
	abee.comments = store
	request := validResultRequest()
	request.WorkspaceID, request.WorkItemID = spaceID, workID
	payload, _ = json.Marshal(request)
	projection := newAbeeProjection(resultID, request, payload)
	for i := 0; i < 2; i++ {
		if err := abee.storeFailure(ctx, *projection, errors.New("mongo unavailable")); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Table("task_progress_abee_outbox").Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("duplicate Abee failure count=%d err=%v", count, err)
	}
	if err := abee.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("task_progress_abee_outbox").Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("successful Abee retry count=%d err=%v", count, err)
	}
	if len(store.documents) != 1 {
		t.Fatal("Abee compensation did not project its result")
	}
}
