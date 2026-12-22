package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

type activityEventTestUsers struct {
	user  *model.Users
	users map[string]*model.Users
	err   error
}

func (f activityEventTestUsers) FindOne(_ context.Context, id string) (*model.Users, error) {
	if f.err != nil {
		return nil, f.err
	}
	if user, ok := f.users[id]; ok {
		return user, nil
	}
	return f.user, nil
}

type activityEventTestStore struct {
	document     activityEventDocument
	err          error
	sequence     int64
	sequenceErr  error
	insertCalled bool
}

func (s *activityEventTestStore) Insert(_ context.Context, document activityEventDocument) error {
	s.insertCalled = true
	s.document = document
	return s.err
}

func (s *activityEventTestStore) NextSequence(context.Context) (int64, error) {
	return s.sequence, s.sequenceErr
}

func visibleChange(visible bool) *bool { return &visible }

func TestActivityEventServicePreservesPersistedBusinessSequence(t *testing.T) {
	for _, sequence := range []int64{0, 17, -1} {
		command := CreateActivityEventCommand{ObjectType: "project", ObjectID: "project-1", EventType: "project_created", ActionType: "create", Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system", DedupeKey: "project-1:create", SourceSequence: sequence}
		payload, err := json.Marshal(command)
		if err != nil {
			t.Fatal(err)
		}
		var decoded CreateActivityEventCommand
		if err := json.Unmarshal(payload, &decoded); err != nil {
			t.Fatal(err)
		}
		store := &activityEventTestStore{sequence: 41}
		if sequence > 0 {
			store.sequenceErr = errors.New("arrival allocator must not be used")
		}
		err = newActivityEventService(nil, store).CreateActivityEvent(context.Background(), decoded)
		if sequence < 0 {
			if err == nil || store.insertCalled {
				t.Fatal("negative producer sequence was accepted")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		want := sequence
		if sequence == 0 {
			want = 41
		}
		if store.document.Sequence != want {
			t.Fatalf("persisted sequence=%d want %d", store.document.Sequence, want)
		}
	}
}

func TestActivityEventServiceFiltersChangesBeforeRenderingSummary(t *testing.T) {
	now := time.Date(2026, 8, 11, 9, 30, 0, 0, time.UTC)
	store := &activityEventTestStore{sequence: 41}
	service := newActivityEventService(activityEventTestUsers{user: &model.Users{
		Id: "user-1", Username: "张三", AvatarURL: sql.NullString{String: "https://avatar", Valid: true},
	}}, store)
	service.now = func() time.Time { return now }

	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_status_changed", ActionType: "status_flow",
		Actor: ActivityEventActorInput{Type: activityActorUser, UserID: "user-1"}, OccurredAt: now,
		Source: "web", DedupeKey: "requirement_status:req-1:op-1", OperationID: "op-1",
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{
			{Field: "secret", Label: "机密字段", OldValue: "secret-old", NewValue: "secret-new", Visible: visibleChange(false)},
			{Field: "status", Label: "状态", OldValue: "待处理", NewValue: "进行中", Visible: visibleChange(true)},
		}},
	})
	if err != nil {
		t.Fatalf("CreateActivityEvent() error = %v", err)
	}
	if got, want := store.document.Summary, "将需求状态从「待处理」变更为「进行中」"; got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
	if store.document.Detail == nil || store.document.Detail.Sentence == nil {
		t.Fatal("expected persisted sentence snapshot")
	}
	if store.document.Detail.Sentence.Template != ActivitySentenceFromTo || store.document.Detail.Sentence.Verb != "将需求状态从" {
		t.Fatalf("sentence = %#v", store.document.Detail.Sentence)
	}
	if len(store.document.Detail.Changes) != 1 || store.document.Detail.Changes[0].NewDisplay == nil || store.document.Detail.Changes[0].NewDisplay.Type != ActivityDisplayTypeStatus {
		t.Fatalf("status display = %#v", store.document.Detail.Changes)
	}
	if len(store.document.Detail.Changes) != 1 || store.document.Detail.Changes[0].Field != "status" {
		t.Fatalf("persisted changes = %#v, want only visible status", store.document.Detail.Changes)
	}
	if store.document.Actor.AvatarURL != "https://avatar" {
		t.Fatalf("actor snapshot = %#v", store.document.Actor)
	}
	if store.document.OccurredAt != now || store.document.CreatedAt != now {
		t.Fatalf("timestamps = %#v", store.document)
	}
	if store.document.Sequence != 41 {
		t.Fatalf("sequence = %d, want 41", store.document.Sequence)
	}
}

func TestActivityEventServiceHidesDeniedTimelineFields(t *testing.T) {
	service := newActivityEventService(activityEventTestUsers{user: &model.Users{Id: "user-1", Username: "张三"}}, &activityEventTestStore{sequence: 1})
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: "req-1", EventType: "requirement_watchers_changed", ActionType: "update",
		Actor: ActivityEventActorInput{Type: activityActorUser, UserID: "user-1"}, Source: "web", DedupeKey: "req-1:watchers",
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "watchers", OldValue: "a", NewValue: "b"}}},
	})
	if !errors.Is(err, ErrActivityEventHidden) {
		t.Fatalf("error = %v, want ErrActivityEventHidden", err)
	}
}

func TestActivityEventServiceHidesAllInvisibleChanges(t *testing.T) {
	service := newActivityEventService(activityEventTestUsers{user: &model.Users{Id: "user-1", Username: "张三"}}, &activityEventTestStore{sequence: 1})
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: "bug-1", EventType: "bug_status_changed", ActionType: "status_flow",
		Actor: ActivityEventActorInput{Type: activityActorUser, UserID: "user-1"}, Source: "web", DedupeKey: "bug-1:status",
		Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "secret", OldValue: "old", NewValue: "new", Visible: visibleChange(false)}}},
	})
	if !errors.Is(err, ErrActivityEventHidden) {
		t.Fatalf("error = %v, want ErrActivityEventHidden", err)
	}
}

func TestActivityEventServiceUsesSystemActorSnapshot(t *testing.T) {
	store := &activityEventTestStore{sequence: 1}
	service := newActivityEventService(nil, store)
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "project", ObjectID: "project-1", EventType: "project_created", ActionType: "create",
		Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system", DedupeKey: "project-1:create",
	})
	if err != nil {
		t.Fatalf("CreateActivityEvent() error = %v", err)
	}
	if store.document.Actor.Name != "Codrive 系统" || store.document.Actor.SystemKey != "codrive_system" {
		t.Fatalf("system actor = %#v", store.document.Actor)
	}
}

func TestActivityEventServiceUsesNimbusActorDisplayName(t *testing.T) {
	store := &activityEventTestStore{sequence: 1}
	service := newActivityEventService(nil, store)
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "requirement", ObjectID: "req-1", EventType: "nimbus_release_created", ActionType: "status_flow",
		Actor: ActivityEventActorInput{Type: activityActorSystem, SystemKey: "nimbus"}, Source: "sync", DedupeKey: "req-1:nimbus",
		Detail: &ActivityEventDetailInput{DetailTarget: map[string]any{"releaseOrderId": "ro-1", "workItemTitle": "灰度发布"}},
	})
	if err != nil {
		t.Fatalf("CreateActivityEvent() error = %v", err)
	}
	if store.document.Actor.Name != "云枢" || store.document.Actor.SystemKey != "nimbus" {
		t.Fatalf("nimbus actor = %#v", store.document.Actor)
	}
}

func TestActivityEventServiceRejectsCallerRenderedBusinessSummary(t *testing.T) {
	store := &activityEventTestStore{sequence: 1}
	service := newActivityEventService(nil, store)
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "project", ObjectID: "project-1", EventType: "project_created", ActionType: "create",
		Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system", DedupeKey: "project-1:create",
		Summary: "不应由调用方提供",
	})
	if !errors.Is(err, ErrActivitySummaryForbidden) {
		t.Fatalf("error = %v, want ErrActivitySummaryForbidden", err)
	}
	if store.insertCalled {
		t.Fatal("event must not be persisted when its summary is caller-rendered")
	}
}

func TestActivityEventServiceSurfacesSequenceAllocationFailure(t *testing.T) {
	sequenceErr := errors.New("sequence unavailable")
	store := &activityEventTestStore{sequenceErr: sequenceErr}
	service := newActivityEventService(nil, store)
	err := service.CreateActivityEvent(context.Background(), CreateActivityEventCommand{
		ObjectType: "project", ObjectID: "project-1", EventType: "project_created", ActionType: "create",
		Actor: ActivityEventActorInput{Type: activityActorSystem}, Source: "system", DedupeKey: "project-1:create",
	})
	if !errors.Is(err, sequenceErr) {
		t.Fatalf("error = %v, want sequence error", err)
	}
}
