package reconcile

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"gateai_aicp/apps/event-consumer/internal/contract"
	"gateai_aicp/apps/event-consumer/internal/model"
)

type recordedPermissionEvent struct {
	resource  string
	record    map[string]any
	operation string
	lane      string
}

type fakePermissionProcessor struct {
	events     []recordedPermissionEvent
	failAtCall int
}

func (p *fakePermissionProcessor) ProcessRecord(
	_ context.Context,
	resource string,
	record map[string]any,
	operation string,
	lane string,
) error {
	p.events = append(p.events, recordedPermissionEvent{resource, record, operation, lane})
	if p.failAtCall > 0 && len(p.events) == p.failAtCall {
		return errors.New("synthetic processor failure")
	}
	return nil
}

type fakePermissionStore struct {
	job        model.PermissionReconcileJob
	groups     []map[string]any
	userIDs    []string
	failedWith error
}

func (s *fakePermissionStore) Claim(
	_ context.Context,
	_, _, owner string,
	_ time.Time,
	_ time.Duration,
) (model.PermissionReconcileJob, bool, error) {
	if s.job.Status == string(contract.PermissionReconcileCompleted) {
		return s.job, false, nil
	}
	s.job.Status = string(contract.PermissionReconcileRunning)
	s.job.LeaseOwner = owner
	return s.job, true, nil
}

func (s *fakePermissionStore) ListGroups(_ context.Context, cursor string, _ int) ([]map[string]any, error) {
	if cursor != "" {
		return nil, nil
	}
	return s.groups, nil
}

func (s *fakePermissionStore) ListUserIDs(_ context.Context, cursor string, _ int) ([]string, error) {
	if cursor != "" {
		return nil, nil
	}
	return s.userIDs, nil
}

func (s *fakePermissionStore) AdvanceGroups(
	_ context.Context,
	_, _, _, cursor string,
	count int,
	_ time.Time,
	_ time.Duration,
) error {
	s.job.GroupCursor = cursor
	s.job.GroupsProcessed += int64(count)
	return nil
}

func (s *fakePermissionStore) AdvanceUsers(
	_ context.Context,
	_, _, _, cursor string,
	count int,
	_ time.Time,
	_ time.Duration,
) error {
	s.job.UserCursor = cursor
	s.job.UsersProcessed += int64(count)
	return nil
}

func (s *fakePermissionStore) Complete(_ context.Context, _, _, _ string, _ time.Time) error {
	s.job.Status = string(contract.PermissionReconcileCompleted)
	return nil
}

func (s *fakePermissionStore) Fail(_ context.Context, _, _, _ string, cause error, _ time.Time) error {
	s.job.Status = string(contract.PermissionReconcileFailed)
	s.failedWith = cause
	return nil
}

func TestPermissionRunnerBuildsBothSnapshotKinds(t *testing.T) {
	startedAt := time.Date(2026, 8, 24, 10, 0, 0, 0, time.UTC)
	store := &fakePermissionStore{
		job: model.PermissionReconcileJob{
			Env: "prod", Generation: "permission-v1", Status: "pending", StartedAt: &startedAt,
		},
		groups:  []map[string]any{{"id": "g-1"}, {"id": "g-2"}},
		userIDs: []string{"u-1", "u-2"},
	}
	processor := &fakePermissionProcessor{}
	runner := testPermissionRunner(store, processor, startedAt)

	done, err := runner.runOnce(context.Background())
	if err != nil {
		t.Fatalf("runOnce() error = %v", err)
	}
	if !done || store.job.Status != string(contract.PermissionReconcileCompleted) {
		t.Fatalf("done=%v status=%q", done, store.job.Status)
	}
	if store.job.GroupCursor != "g-2" || store.job.GroupsProcessed != 2 {
		t.Fatalf("group progress = cursor %q count %d", store.job.GroupCursor, store.job.GroupsProcessed)
	}
	if store.job.UserCursor != "u-2" || store.job.UsersProcessed != 2 {
		t.Fatalf("user progress = cursor %q count %d", store.job.UserCursor, store.job.UsersProcessed)
	}
	if len(processor.events) != 3 {
		t.Fatalf("event count = %d, want 3", len(processor.events))
	}
	for i, event := range processor.events {
		if event.operation != "changed" || event.lane != "backfill" {
			t.Fatalf("event %d operation/lane = %q/%q", i, event.operation, event.lane)
		}
	}
	if processor.events[0].resource != "userGroupPermission" || processor.events[1].resource != "userGroupPermission" {
		t.Fatalf("group resources = %#v", processor.events[:2])
	}
	roleEvent := processor.events[2]
	if roleEvent.resource != "userRolePermission" {
		t.Fatalf("role resource = %q", roleEvent.resource)
	}
	items, ok := roleEvent.record["items"].([]map[string]string)
	if !ok || !reflect.DeepEqual(items, []map[string]string{{"userId": "u-1"}, {"userId": "u-2"}}) {
		t.Fatalf("role items = %#v", roleEvent.record["items"])
	}
}

func TestPermissionRunnerSkipsCompletedGeneration(t *testing.T) {
	store := &fakePermissionStore{job: model.PermissionReconcileJob{Status: string(contract.PermissionReconcileCompleted)}}
	processor := &fakePermissionProcessor{}
	runner := testPermissionRunner(store, processor, time.Now())

	done, err := runner.runOnce(context.Background())
	if err != nil || !done {
		t.Fatalf("runOnce() = done %v error %v", done, err)
	}
	if len(processor.events) != 0 {
		t.Fatalf("completed generation emitted %d events", len(processor.events))
	}
}

func TestPermissionRunnerDoesNotAdvanceFailedGroupBatch(t *testing.T) {
	startedAt := time.Now()
	store := &fakePermissionStore{
		job:    model.PermissionReconcileJob{Status: "pending", StartedAt: &startedAt},
		groups: []map[string]any{{"id": "g-1"}, {"id": "g-2"}},
	}
	processor := &fakePermissionProcessor{failAtCall: 2}
	runner := testPermissionRunner(store, processor, startedAt)

	done, err := runner.runOnce(context.Background())
	if err == nil || done {
		t.Fatalf("runOnce() = done %v error %v", done, err)
	}
	if store.job.GroupCursor != "" || store.job.GroupsProcessed != 0 {
		t.Fatalf("failed batch advanced progress: cursor %q count %d", store.job.GroupCursor, store.job.GroupsProcessed)
	}
	if store.job.Status != string(contract.PermissionReconcileFailed) || store.failedWith == nil {
		t.Fatalf("failure not persisted: status %q cause %v", store.job.Status, store.failedWith)
	}
}

func TestStableUserBatchID(t *testing.T) {
	first := stableUserBatchID("prod", "v1", []string{"u-1", "u-2"})
	if first == "" || first != stableUserBatchID("prod", "v1", []string{"u-1", "u-2"}) {
		t.Fatalf("batch ID is not stable: %q", first)
	}
	if first == stableUserBatchID("prod", "v2", []string{"u-1", "u-2"}) {
		t.Fatal("batch ID must change with generation")
	}
	if first == stableUserBatchID("prod", "v1", []string{"u-1", "u-3"}) {
		t.Fatal("batch ID must cover the complete user set")
	}
}

func testPermissionRunner(store permissionStore, processor RecordProcessor, now time.Time) *PermissionRunner {
	return &PermissionRunner{
		store: store, processor: processor, env: "prod", generation: "permission-v1",
		batchSize: 200, owner: "owner-1", lease: time.Minute, pollInterval: time.Millisecond,
		now: func() time.Time { return now },
	}
}
