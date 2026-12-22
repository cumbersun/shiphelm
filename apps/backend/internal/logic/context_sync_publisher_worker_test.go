package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/contextsync"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type contextSyncPublisherFake struct {
	messages []contextsync.Message
	err      error
}

func (p *contextSyncPublisherFake) Publish(_ context.Context, message contextsync.Message) error {
	p.messages = append(p.messages, message)
	return p.err
}

func (*contextSyncPublisherFake) Close() error { return nil }

type contextSyncPublishRepoFake struct {
	jobs         []repo.ContextSyncPublishJob
	claimedLimit int
	claimedLease int
	claimLimits  []int
	acked        []repo.ContextSyncPublishJob
	retried      []repo.ContextSyncPublishJob
	retryAt      time.Time
	retryCode    string
}

func (*contextSyncPublishRepoFake) CheckReady(context.Context) error { return nil }

func (*contextSyncPublishRepoFake) StoreFailed(context.Context, string, string, string, time.Time, time.Time, string) error {
	return nil
}

func (r *contextSyncPublishRepoFake) Claim(_ context.Context, limit, lease int) ([]repo.ContextSyncPublishJob, error) {
	r.claimedLimit, r.claimedLease = limit, lease
	r.claimLimits = append(r.claimLimits, limit)
	if limit > len(r.jobs) {
		limit = len(r.jobs)
	}
	jobs := append([]repo.ContextSyncPublishJob(nil), r.jobs[:limit]...)
	r.jobs = r.jobs[limit:]
	return jobs, nil
}

func (r *contextSyncPublishRepoFake) Acknowledge(_ context.Context, job repo.ContextSyncPublishJob) (bool, error) {
	r.acked = append(r.acked, job)
	return true, nil
}

func (r *contextSyncPublishRepoFake) Retry(_ context.Context, job repo.ContextSyncPublishJob, availableAt time.Time, code string) (bool, error) {
	r.retried = append(r.retried, job)
	r.retryAt, r.retryCode = availableAt, code
	return true, nil
}

func TestBuildContextSyncMessageMatchesWireContract(t *testing.T) {
	occurredAt := time.Date(2026, 8, 24, 8, 0, 0, 0, time.UTC)
	job := repo.ContextSyncPublishJob{
		ObjectType: "task_artifact", ObjectID: "artifact-1",
		EventID: "10000000-0000-4000-8000-000000000001", OccurredAt: occurredAt, Generation: 7,
	}
	message, err := buildContextSyncMessage("default", job)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(message.Key), "default:task_artifact:artifact-1"; got != want {
		t.Fatalf("key=%q want=%q", got, want)
	}
	wantValue := `{"event_id":"10000000-0000-4000-8000-000000000001","module":"context","event_type":"sync_file","namespace_id":"default","occurred_at":"2026-08-24T08:00:00Z","schema_version":1,"payload":{"sync_mode":"OBJECT_DIRTY","object_type":"task_artifact","object_id":"artifact-1"}}`
	if got := string(message.Value); got != wantValue {
		t.Fatalf("value=%s want=%s", got, wantValue)
	}
	firstID := job.EventID
	second, err := buildContextSyncMessage("default", job)
	if err != nil {
		t.Fatal(err)
	}
	var secondEnvelope struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal(second.Value, &secondEnvelope); err != nil {
		t.Fatal(err)
	}
	if secondEnvelope.EventID != firstID {
		t.Fatalf("retry event_id changed: %q -> %q", firstID, secondEnvelope.EventID)
	}
	if string(second.Value) != string(message.Value) {
		t.Fatal("retry must reproduce the original event envelope")
	}
	newMutation := job
	newMutation.EventID = "10000000-0000-4000-8000-000000000002"
	newMutation.OccurredAt = occurredAt.Add(2 * time.Minute)
	third, err := buildContextSyncMessage("default", newMutation)
	if err != nil {
		t.Fatal(err)
	}
	var thirdEnvelope struct {
		EventID string `json:"event_id"`
	}
	if err := json.Unmarshal(third.Value, &thirdEnvelope); err != nil {
		t.Fatal(err)
	}
	if thirdEnvelope.EventID == firstID {
		t.Fatalf("new mutation reused event_id %q", firstID)
	}
}

func TestBuildContextSyncMessageRestoresActivityAttachmentAlias(t *testing.T) {
	job := repo.ContextSyncPublishJob{
		ObjectType: "task_artifact", ObjectID: "activity_attachment:attachment-1",
		EventID: "10000000-0000-4000-8000-000000000009", OccurredAt: time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC), Generation: 1,
	}
	message, err := buildContextSyncMessage("default", job)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(message.Key), "default:activity_attachment:attachment-1"; got != want {
		t.Fatalf("key=%q want=%q", got, want)
	}
	var envelope struct {
		Payload struct {
			ObjectType string `json:"object_type"`
			ObjectID   string `json:"object_id"`
		} `json:"payload"`
	}
	if err := json.Unmarshal(message.Value, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Payload.ObjectType != "activity_attachment" || envelope.Payload.ObjectID != "attachment-1" {
		t.Fatalf("payload=%+v", envelope.Payload)
	}
}

func TestRunContextSyncPublisherBatchPublishesAndAcknowledges(t *testing.T) {
	store := &contextSyncPublishRepoFake{jobs: []repo.ContextSyncPublishJob{
		{ObjectType: "task_artifact", ObjectID: "artifact-1", EventID: "10000000-0000-4000-8000-000000000001", OccurredAt: time.Now().UTC(), Generation: 1},
		{ObjectType: "requirement_asset", ObjectID: "asset-1", EventID: "10000000-0000-4000-8000-000000000002", OccurredAt: time.Now().UTC(), Generation: 2},
	}}
	publisher := &contextSyncPublisherFake{}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{ContextSync: config.ContextSyncConf{
			Enabled: true, NamespaceID: "default", BatchSize: 25, LeaseSeconds: 45,
		}},
		ContextSyncPublisher: publisher, ContextSyncPublishRepo: store,
	}
	published, err := runContextSyncPublisherBatch(context.Background(), svcCtx)
	if err != nil {
		t.Fatal(err)
	}
	if published != 2 || len(publisher.messages) != 2 || len(store.acked) != 2 || len(store.retried) != 0 {
		t.Fatalf("published=%d messages=%d acked=%d retried=%d", published, len(publisher.messages), len(store.acked), len(store.retried))
	}
	if store.claimedLimit != 1 || store.claimedLease != 45 {
		t.Fatalf("claim limit=%d lease=%d", store.claimedLimit, store.claimedLease)
	}
	if len(store.claimLimits) != 3 {
		t.Fatalf("claim calls=%d want 3 (two jobs plus empty check)", len(store.claimLimits))
	}
	for _, limit := range store.claimLimits {
		if limit != 1 {
			t.Fatalf("claim limit sequence=%v; every lease must be acquired immediately before one publish", store.claimLimits)
		}
	}
}

func TestRunContextSyncPublisherBatchDefersKafkaFailure(t *testing.T) {
	store := &contextSyncPublishRepoFake{jobs: []repo.ContextSyncPublishJob{
		{ObjectType: "task_artifact", ObjectID: "artifact-1", EventID: "10000000-0000-4000-8000-000000000001", OccurredAt: time.Now().UTC(), Generation: 1, Attempts: 2},
	}}
	publisher := &contextSyncPublisherFake{err: errors.New("Kafka unavailable")}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{ContextSync: config.ContextSyncConf{
			Enabled: true, NamespaceID: "default", RetryBaseSeconds: 5, RetryMaxSeconds: 300,
		}},
		ContextSyncPublisher: publisher, ContextSyncPublishRepo: store,
	}
	started := time.Now()
	published, err := runContextSyncPublisherBatch(context.Background(), svcCtx)
	if err != nil {
		t.Fatal(err)
	}
	if published != 0 || len(store.acked) != 0 || len(store.retried) != 1 {
		t.Fatalf("published=%d acked=%d retried=%d", published, len(store.acked), len(store.retried))
	}
	if delay := store.retryAt.Sub(started); delay < 19*time.Second || delay > 22*time.Second {
		t.Fatalf("retry delay=%s want about 20s", delay)
	}
	if store.retryCode == "" || store.retryCode == publisher.err.Error() {
		t.Fatalf("retry code must be a non-sensitive error type, got %q", store.retryCode)
	}
}

func TestContextSyncRetryDelayCapsExponent(t *testing.T) {
	if got := contextSyncRetryDelay(0, 5, 300); got != 5*time.Second {
		t.Fatalf("first retry=%s", got)
	}
	if got := contextSyncRetryDelay(20, 5, 300); got != 300*time.Second {
		t.Fatalf("capped retry=%s", got)
	}
}
