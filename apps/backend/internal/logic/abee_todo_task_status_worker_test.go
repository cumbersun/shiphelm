package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type taskStatusStoreFake struct {
	item              repo.AbeeTodoItem
	found             bool
	updated           string
	completed         *time.Time
	status, errorCode string
}

func (s *taskStatusStoreFake) EnqueueTaskStatusEvent(context.Context, string, string, string, string, int) error {
	return nil
}
func (s *taskStatusStoreFake) ClaimTaskStatusEvents(context.Context, string, string, int, time.Duration) ([]repo.AbeeTodoTaskStatusEvent, error) {
	return nil, nil
}
func (s *taskStatusStoreFake) EnqueueTaskStatusReconciliations(context.Context, string, string, int, time.Duration) (int64, error) {
	return 0, nil
}
func (s *taskStatusStoreFake) LoadByTaskGUID(context.Context, string, string, string) (repo.AbeeTodoItem, bool, error) {
	return s.item, s.found, nil
}
func (s *taskStatusStoreFake) FinishTaskStatusEvent(_ context.Context, _ repo.AbeeTodoTaskStatusEvent, status string, updated time.Time, completed *time.Time, _ time.Time, code string) (bool, error) {
	s.status, s.errorCode = status, code
	if !updated.IsZero() {
		s.updated = updated.Format(time.RFC3339Nano)
	}
	s.completed = completed
	return true, nil
}

func statusTask(item repo.AbeeTodoItem, status, updated, completed string) *larktask.Task {
	return &larktask.Task{Guid: strPtr(item.TaskGUID), Extra: strPtr(item.ID), Status: strPtr(status), UpdatedAt: strPtr(updated), CompletedAt: optionalTaskString(completed), Origin: &larktask.Origin{Href: &larktask.Href{Url: strPtr(item.SourceURL)}}}
}

func optionalTaskString(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func TestValidateAbeeTaskStatusReadbackRequiresExactOriginAndIdentity(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "todo-1", TaskGUID: "guid-1", SourceURL: "https://lark.example/source/om_1", Status: "CREATED"}
	for _, tc := range []struct {
		name string
		task *larktask.Task
		want string
	}{
		{"done", statusTask(item, "done", "1792454401000", "1792454400000"), "done"},
		{"reopened", statusTask(item, "todo", "1792454402000", ""), "todo"},
		{"reopened-zero-completion", statusTask(item, "todo", "1792454402000", "0"), "todo"},
		{"wrong-guid", statusTask(item, "done", "1792454401000", "1792454400000"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "wrong-guid" {
				tc.task.Guid = strPtr("other")
			}
			got, _, _, err := ValidateAbeeTaskStatusReadback(item, tc.task)
			if (err == nil) != (tc.want != "") || got != tc.want {
				t.Fatalf("status=%s err=%v", got, err)
			}
		})
	}
	wrongOrigin := statusTask(item, "done", "1792454401000", "1792454400000")
	wrongOrigin.Origin.Href.Url = strPtr("https://lark.example/source/other")
	if _, _, _, err := ValidateAbeeTaskStatusReadback(item, wrongOrigin); err == nil {
		t.Fatal("accepted task linked to another message")
	}
	missingCompletion := statusTask(item, "done", "1792454401000", "")
	if _, _, _, err := ValidateAbeeTaskStatusReadback(item, missingCompletion); err == nil {
		t.Fatal("accepted done without completion timestamp")
	}
	contradictoryOpen := statusTask(item, "todo", "1792454401000", "1792454400000")
	if _, _, _, err := ValidateAbeeTaskStatusReadback(item, contradictoryOpen); err == nil {
		t.Fatal("accepted open task that still carries a completed timestamp")
	}
}

func TestProcessAbeeTodoTaskStatusEventUsesRemoteReadbackAndRetriesFailures(t *testing.T) {
	now := time.Unix(1792454403, 0).UTC()
	item := repo.AbeeTodoItem{ID: "todo-1", Environment: "test", AppID: "cli_dev", TaskGUID: "guid-1", SourceURL: "https://lark.example/source/om_1", Status: "CREATED"}
	store := &taskStatusStoreFake{item: item, found: true}
	event := repo.AbeeTodoTaskStatusEvent{ID: "event-row", ClaimToken: "claim", Environment: "test", AppID: "cli_dev", TaskGUID: item.TaskGUID, ObjectType: 6}
	api := &fakeAbeeTodoTaskGetter{task: statusTask(item, "done", "1792454402000", "1792454401000")}
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err != nil || store.status != "done" || store.errorCode != "" || store.completed == nil || api.guid != item.TaskGUID {
		t.Fatalf("done readback status=%s code=%s err=%v", store.status, store.errorCode, err)
	}
	store.item.Status = "COMPLETED"
	api.task = statusTask(item, "todo", "1792454403000", "")
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err != nil || store.status != "todo" || store.completed != nil {
		t.Fatalf("reopen status=%s completed=%v err=%v", store.status, store.completed, err)
	}
	api.err = errors.New("temporary transport failure")
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err == nil || store.errorCode != "REMOTE_READ_FAILED" {
		t.Fatalf("failed GET was not retained for retry: code=%s err=%v", store.errorCode, err)
	}
	api.err = nil
	api.task = statusTask(item, "done", "1792454404000", "")
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err == nil || store.errorCode != "REMOTE_READ_UNVERIFIED" {
		t.Fatalf("incomplete GET was not retained for retry: code=%s err=%v", store.errorCode, err)
	}
	for _, tc := range []struct {
		code int
		want string
	}{{1470404, "REMOTE_TASK_NOT_FOUND"}, {99991672, "REMOTE_SCOPE_DENIED"}} {
		api.err = &larkopenapi.TodoTaskAPIError{Code: tc.code}
		if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err == nil || store.errorCode != tc.want {
			t.Fatalf("structured API failure code=%d stored=%s err=%v", tc.code, store.errorCode, err)
		}
	}
	api.task = statusTask(item, "done", "1792454404000", "1792454403000")
	api.err = nil
	api.task.Origin.Href.Url = strPtr("https://lark.example/source/unrelated")
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err == nil || store.errorCode != "IDENTITY_MISMATCH" {
		t.Fatalf("source mismatch was not failed closed: code=%s err=%v", store.errorCode, err)
	}
	store.item.Status = "CANCELLED"
	api.task = statusTask(item, "done", "1792454404000", "1792454403000")
	if err := ProcessAbeeTodoTaskStatusEvent(context.Background(), store, api, event, now); err != nil || store.status != "" {
		t.Fatalf("cancelled TODO must not be overwritten: status=%s err=%v", store.status, err)
	}
}

func TestAbeeTaskStatusObserverPersistsOnlyMatchingTaskStatusEvents(t *testing.T) {
	store := &taskStatusStoreFake{}
	observer := newAbeeTodoTaskStatusObserver(store, "test", "cli_dev")
	if observer == nil {
		t.Fatal("missing observer")
	}
	event := larkabee.TaskUpdateEvent{EventID: "event", AppID: "cli_dev", TaskID: "guid", ObjectType: 5}
	if err := observer(context.Background(), event); err != nil {
		t.Fatal(err)
	}
	if err := observer(context.Background(), larkabee.TaskUpdateEvent{AppID: "other", ObjectType: 5}); err == nil {
		t.Fatal("accepted another app")
	}
}
