package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

type activityAuditTestStore struct {
	document     activityAuditLogDocument
	err          error
	insertCalled bool
}

func (s *activityAuditTestStore) Insert(_ context.Context, document activityAuditLogDocument) error {
	s.insertCalled = true
	s.document = document
	return s.err
}

func TestActivityAuditServicePersistsImmutableAuditDocument(t *testing.T) {
	now := time.Date(2026, 8, 13, 9, 0, 0, 0, time.UTC)
	store := &activityAuditTestStore{}
	service := newActivityAuditService(activityEventTestUsers{user: &model.Users{
		Id: "user-1", Username: "张三", AvatarURL: sql.NullString{String: "https://avatar", Valid: true},
	}}, store)
	service.now = func() time.Time { return now }

	visible := true
	before := map[string]any{"status": "待处理", "members": []any{map[string]any{"id": "u1"}}}
	after := map[string]any{"status": "进行中"}
	changes := []ActivityFieldChange{{Field: "status", OldValue: "待处理", NewValue: map[string]any{"value": "进行中"}, Visible: &visible}}
	err := service.Create(context.Background(), CreateActivityAuditLogCommand{
		ResourceType: "requirement", ResourceID: "req-1", ActionType: "status_flow",
		Actor:      ActivityEventActorInput{Type: activityActorUser, UserID: "user-1"},
		OccurredAt: now, Source: "web", RequestID: "request-1", OperationID: "operation-1", DedupeKey: "audit-1",
		BeforeSnapshot: before, AfterSnapshot: after, Changes: changes,
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if !store.insertCalled || store.document.AuditID == "" {
		t.Fatalf("audit was not inserted: %+v", store)
	}
	if store.document.ResourceType != "requirement" || store.document.ResourceID != "req-1" || store.document.ActionType != "status_flow" {
		t.Fatalf("resource fields = %+v", store.document)
	}
	if store.document.Actor.Name != "张三" || store.document.Actor.AvatarURL != "https://avatar" {
		t.Fatalf("actor snapshot = %+v", store.document.Actor)
	}
	if store.document.OccurredAt != now || store.document.CreatedAt != now || store.document.DedupeKey != "audit-1" {
		t.Fatalf("audit metadata = %+v", store.document)
	}

	before["status"] = "篡改"
	after["status"] = "篡改"
	before["members"].([]any)[0].(map[string]any)["id"] = "篡改"
	changes[0].NewValue.(map[string]any)["value"] = "篡改"
	if store.document.BeforeSnapshot["status"] != "待处理" || store.document.AfterSnapshot["status"] != "进行中" {
		t.Fatalf("audit retained caller-owned scalar input: %+v", store.document)
	}
	if members := store.document.BeforeSnapshot["members"].([]any); members[0].(map[string]any)["id"] != "u1" {
		t.Fatalf("nested audit snapshot was mutated: %+v", store.document.BeforeSnapshot)
	}
	if changeValue := store.document.Changes[0].NewValue.(map[string]any)["value"]; changeValue != "进行中" {
		t.Fatalf("nested audit change was mutated: %+v", store.document.Changes)
	}
}

func TestActivityAuditServiceAllowsOptionalDedupeKeyAndDefaultsOccurrenceTime(t *testing.T) {
	now := time.Date(2026, 8, 13, 10, 0, 0, 0, time.UTC)
	store := &activityAuditTestStore{}
	service := newActivityAuditService(nil, store)
	service.now = func() time.Time { return now }

	err := service.Create(context.Background(), CreateActivityAuditLogCommand{
		ResourceType: "bug", ResourceID: "bug-1", ActionType: "create",
		Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system",
	})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if store.document.OccurredAt != now || store.document.DedupeKey != "" {
		t.Fatalf("defaulted document = %+v", store.document)
	}
}

func TestActivityAuditServiceRejectsMissingRequiredIdentity(t *testing.T) {
	store := &activityAuditTestStore{}
	service := newActivityAuditService(nil, store)
	err := service.Create(context.Background(), CreateActivityAuditLogCommand{
		ResourceType: "bug", ActionType: "create", Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system",
	})
	if err == nil {
		t.Fatal("Create() error = nil, want validation error")
	}
	if store.insertCalled {
		t.Fatal("invalid audit must not be inserted")
	}
}

func TestActivityAuditCommandFromEventProjectsChangesToSnapshots(t *testing.T) {
	oldMembers := []any{map[string]any{"id": "user-1"}}
	newMembers := []any{map[string]any{"id": "user-2"}}
	command := activityAuditCommandFromEvent(CreateActivityEventCommand{
		ObjectType: "task", ObjectID: "task-1", DedupeKey: "event-1",
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{
			{Field: "status", OldValue: "待处理", NewValue: "进行中"},
			{Field: "members", OldValue: oldMembers, NewValue: newMembers},
			{Field: "", OldValue: "ignored", NewValue: "ignored"},
		}},
	})
	if command.DedupeKey != "activity-event:event-1" || command.ActionType != activityEventAuditActionType || command.ResourceType != "task" {
		t.Fatalf("audit command = %+v", command)
	}
	if command.BeforeSnapshot["status"] != "待处理" || command.AfterSnapshot["status"] != "进行中" {
		t.Fatalf("status snapshots = before=%+v after=%+v", command.BeforeSnapshot, command.AfterSnapshot)
	}
	if len(command.BeforeSnapshot) != 2 || len(command.AfterSnapshot) != 2 {
		t.Fatalf("empty change field leaked into snapshots: before=%+v after=%+v", command.BeforeSnapshot, command.AfterSnapshot)
	}
	oldMembers[0].(map[string]any)["id"] = "mutated"
	newMembers[0].(map[string]any)["id"] = "mutated"
	if command.BeforeSnapshot["members"].([]any)[0].(map[string]any)["id"] != "user-1" || command.AfterSnapshot["members"].([]any)[0].(map[string]any)["id"] != "user-2" {
		t.Fatalf("event snapshot retained mutable values: before=%+v after=%+v", command.BeforeSnapshot, command.AfterSnapshot)
	}
}

func TestActivityAuditCommandFromEventOmitsEmptyDedupeKey(t *testing.T) {
	command := activityAuditCommandFromEvent(CreateActivityEventCommand{ObjectType: "task", ObjectID: "task-1"})
	if command.DedupeKey != "" {
		t.Fatalf("empty event dedupe key produced %q", command.DedupeKey)
	}
}
