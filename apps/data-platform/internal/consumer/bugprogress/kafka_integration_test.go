package bugprogressconsumer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"gateai_aicp/apps/data-platform/internal/config"
	bugstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/bugprogress"
	taskstore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	"gateai_aicp/apps/data-platform/internal/platform/messagequeue"
	bugservice "gateai_aicp/apps/data-platform/internal/service/bugprogress"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	_ "github.com/lib/pq"
	"github.com/segmentio/kafka-go"
)

// Opt-in local integration: real Kafka + connection-local PostgreSQL tables,
// with an HTTP test server standing in for Backend. No business topics/tables.
func TestBugKafkaPostgresIntegration(t *testing.T) {
	broker := os.Getenv("BUG_PROGRESS_KAFKA_TEST_BROKER")
	dsn := os.Getenv("TASK_PROGRESS_POSTGRES_TEST_DSN")
	if broker == "" || dsn == "" {
		t.Skip("requires BUG_PROGRESS_KAFKA_TEST_BROKER and TASK_PROGRESS_POSTGRES_TEST_DSN")
	}
	host, _, err := net.SplitHostPort(broker)
	if err != nil || (host != "localhost" && !net.ParseIP(host).IsLoopback()) {
		t.Fatal("this test creates disposable topics on a loopback broker only")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err = db.ExecContext(ctx, `SET search_path TO pg_temp`); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../../sql/migrations/add_bug_progress_jobs.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, strings.ReplaceAll(string(raw), "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE")); err != nil {
		t.Fatal(err)
	}
	topic := "req5908-integration-" + taskstore.NewID()
	dlq := topic + "-dlq"
	admin := &kafka.Client{Addr: kafka.TCP(broker), Timeout: 10 * time.Second}
	created, err := admin.CreateTopics(ctx, &kafka.CreateTopicsRequest{Topics: []kafka.TopicConfig{
		{Topic: topic, NumPartitions: 3, ReplicationFactor: 1},
		{Topic: dlq, NumPartitions: 3, ReplicationFactor: 1},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		deleted, err := admin.DeleteTopics(cleanup, &kafka.DeleteTopicsRequest{Topics: []string{topic, dlq}})
		if err != nil {
			t.Errorf("delete this test's topics: %v", err)
			return
		}
		for name, err := range deleted.Errors {
			if err != nil {
				t.Errorf("delete test topic %s: %v", name, err)
			}
		}
	})
	for name, err := range created.Errors {
		if err != nil {
			t.Fatalf("create test topic %s: %v", name, err)
		}
	}
	producer, err := messagequeue.NewKafkaProducer([]string{broker}, topic, dlq)
	if err != nil {
		t.Fatal(err)
	}
	defer producer.Close()
	streamConfig := messagequeue.KafkaStreamConfig{Brokers: []string{broker}, Topic: topic, GroupID: topic}
	stream, err := messagequeue.NewKafkaStream(streamConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stream.Close() }()
	dlqStream, err := messagequeue.NewKafkaStream(messagequeue.KafkaStreamConfig{Brokers: []string{broker}, Topic: dlq, GroupID: dlq})
	if err != nil {
		t.Fatal(err)
	}
	defer dlqStream.Close()

	now := time.Now().UTC()
	bugID, spaceID := taskstore.NewID(), taskstore.NewID()
	const trace = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	var mutex sync.Mutex
	var resultBodies [][]byte
	contextReads := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()
		if r.Header.Get("X-Service-Token") != "integration-token" || r.Header.Get("traceparent") != trace {
			http.Error(w, "missing service identity or trace", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/task-progress/bugs/"+bugID+"/context":
			contextReads++
			_ = json.NewEncoder(w).Encode(bugv1.Context{BugID: bugID, WorkspaceID: spaceID, WorkItemType: "bug", Status: "new", Severity: "critical", DiscoveryPhase: "prod", CreatedAt: now.Add(-2 * time.Hour), ProgressRevision: 1, FetchedAt: now, AssigneeUserIDs: []string{}})
		case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/task-progress/bugs/"+bugID+"/result":
			body, _ := io.ReadAll(r.Body)
			resultBodies = append(resultBodies, body)
			if len(resultBodies) == 1 {
				// Simulate an ambiguous failed receipt after accepting the body.
				http.Error(w, "receipt unavailable", http.StatusServiceUnavailable)
				return
			}
			var request bugv1.ResultRequest
			_ = json.Unmarshal(body, &request)
			_ = json.NewEncoder(w).Encode(bugv1.ResultResponse{ResultID: "integration-result", EngineGeneration: request.EngineGeneration, Replayed: true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL, Timeout: 5 * time.Second, Headers: map[string]string{"X-Service-Token": "integration-token"}})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := bugstore.NewStore(db)
	service, _ := bugservice.New(store, client, nil)
	cfg := config.DefaultConfig().Modules.BugProgress
	cfg.Consumer.Topic, cfg.Consumer.DLQTopic = topic, dlq
	module := &Module{service: service, producer: producer, config: cfg}
	event := bugv1.Event{EventID: taskstore.NewID(), EventType: bugv1.EventTypeTriggered, SchemaVersion: 1, BugID: bugID, WorkspaceID: spaceID, WorkItemType: "bug", ProgressRevision: 1, ChangedFields: []string{"status"}, OldAssigneeUserIDs: []string{}, NewAssigneeUserIDs: []string{}, OccurredAt: now, TriggerCause: bugv1.CauseCreated}
	payload, _ := json.Marshal(event)
	for i := 0; i < 2; i++ {
		if err = producer.Send(ctx, messagequeue.Message{Topic: topic, Key: []byte(bugID), Value: payload, Headers: []messagequeue.Header{{Key: "traceparent", Value: []byte(trace)}}}); err != nil {
			t.Fatal(err)
		}
		delivery, err := stream.Receive(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = module.consumeDelivery(ctx, delivery); err != nil {
			t.Fatal(err)
		}
	}
	var jobs int
	if err = db.QueryRowContext(ctx, `SELECT count(*) FROM bug_progress_jobs`).Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("duplicate event must create one job: %d %v", jobs, err)
	}
	if worked, err := service.RunOne(ctx); !worked || err == nil {
		t.Fatalf("first HTTP receipt must be retried: %v %v", worked, err)
	}
	mutex.Lock()
	firstWrites := len(resultBodies)
	mutex.Unlock()
	var retryState string
	var hasFrozenRequest bool
	if err = db.QueryRowContext(ctx, `SELECT state,request_json IS NOT NULL FROM bug_progress_jobs`).Scan(&retryState, &hasFrozenRequest); err != nil || retryState != "RETRY_WAIT" || !hasFrozenRequest || firstWrites != 1 {
		t.Fatalf("HTTP failure must persist a retry with frozen request: state=%s frozen=%v writes=%d err=%v", retryState, hasFrozenRequest, firstWrites, err)
	}
	// The worker compares due_at against the application clock. The remote
	// test database may have clock skew, so do not use its NOW() to force due.
	updated, err := db.ExecContext(ctx, `UPDATE bug_progress_jobs SET due_at=$1 WHERE state='RETRY_WAIT'`, time.Now().UTC().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if affected, err := updated.RowsAffected(); err != nil || affected != 1 {
		t.Fatalf("expected one retry to be made due: %d %v", affected, err)
	}
	// Recreate the engine to prove the request survives process-local state loss.
	service, _ = bugservice.New(store, client, nil)
	if worked, err := service.RunOne(ctx); !worked || err != nil {
		t.Fatalf("retry: %v %v", worked, err)
	}
	mutex.Lock()
	reads := contextReads
	bodies := append([][]byte(nil), resultBodies...)
	mutex.Unlock()
	if reads != 1 || len(bodies) != 2 || !bytes.Equal(bodies[0], bodies[1]) {
		t.Fatalf("retry must preserve the frozen request: reads=%d bodies=%d", reads, len(bodies))
	}
	var result bugv1.ResultRequest
	if err = json.Unmarshal(bodies[1], &result); err != nil || result.Result.RuleID != "B05" || result.Result.Urgency != "RED" || result.Result.NextHandlerUserIDs == nil {
		t.Fatalf("wire result: %+v %v", result, err)
	}
	var state, savedTrace string
	if err = db.QueryRowContext(ctx, `SELECT state,traceparent FROM bug_progress_jobs`).Scan(&state, &savedTrace); err != nil || state != "SUCCEEDED" || savedTrace != trace {
		t.Fatalf("persisted receipt: %s %s %v", state, savedTrace, err)
	}
	if err = stream.Close(); err != nil {
		t.Fatal(err)
	}
	stream, err = messagequeue.NewKafkaStream(streamConfig)
	if err != nil {
		t.Fatal(err)
	}
	invalid := []byte(`{"workItemType":"task"}`)
	if err = producer.Send(ctx, messagequeue.Message{Topic: topic, Key: []byte(bugID), Value: invalid}); err != nil {
		t.Fatal(err)
	}
	delivery, err := stream.Receive(ctx)
	if err != nil || !bytes.Equal(delivery.Value, invalid) {
		t.Fatalf("restart must resume after committed offsets: %s %v", delivery.Value, err)
	}
	if err = module.consumeDelivery(ctx, delivery); err != nil {
		t.Fatal(err)
	}
	dead, err := dlqStream.Receive(ctx)
	if err != nil || !bytes.Equal(dead.Value, invalid) {
		t.Fatalf("DLQ payload: %s %v", dead.Value, err)
	}
	foundCode := false
	for _, header := range dead.Headers {
		foundCode = foundCode || (header.Key == "x-error-code" && string(header.Value) == "INVALID_BUG_EVENT")
	}
	if !foundCode {
		t.Fatal("DLQ missing error code")
	}
	if err = dead.Ack(); err != nil {
		t.Fatal(err)
	}
	t.Log("real Kafka -> temporary PostgreSQL job -> HTTP retry -> persisted receipt; duplicate, offset recovery and DLQ passed")
}
