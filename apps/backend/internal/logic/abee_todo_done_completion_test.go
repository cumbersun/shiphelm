package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strconv"
	"testing"
	"time"
)

type doneCompletionStoreFake struct {
	begin, finish int
	allow         bool
	status        string
	completed     time.Time
}

func (s *doneCompletionStoreFake) BeginDoneCompletion(context.Context, repo.AbeeTodoDoneProof, repo.AbeeTodoCompletionStart) (string, bool, error) {
	s.begin++
	return "intent", s.allow, nil
}
func (s *doneCompletionStoreFake) FinishDoneCompletion(_ context.Context, _ string, _ repo.AbeeTodoItem, status string, at *time.Time) (bool, error) {
	s.finish++
	s.status = status
	if at != nil {
		s.completed = *at
	}
	return true, nil
}

type doneCompletionAPIFake struct {
	reactionItems []larkopenapi.MessageReaction
	reactionErr   error

	tasks         []*larktask.Task
	gets, patches int
	patchErr      error
}

func (a *doneCompletionAPIFake) GetTodoTask(context.Context, string) (*larktask.Task, error) {
	a.gets++
	if len(a.tasks) == 0 {
		return nil, errors.New("read failed")
	}
	v := a.tasks[0]
	a.tasks = a.tasks[1:]
	return v, nil
}
func (a *doneCompletionAPIFake) CompleteTodoTask(context.Context, string, int64) error {
	a.patches++
	return a.patchErr
}
func doneFixtureTask(status string, updated time.Time, completed *time.Time) *larktask.Task {
	guid, id, url, owner, typ, role := "guid", "item", "https://example.test/source", "ou_b", "user", "assignee"
	update := timeStringMillis(updated)
	task := &larktask.Task{Guid: &guid, Extra: &id, Status: &status, UpdatedAt: &update, Origin: &larktask.Origin{Href: &larktask.Href{Url: &url}}, Members: []*larktask.Member{{Id: &owner, Type: &typ, Role: &role}}}
	if completed != nil {
		value := timeStringMillis(*completed)
		task.CompletedAt = &value
	}
	return task
}
func TestAbeeTodoDoneCompletionSingleWriteAndReadback(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	done := now.Add(-time.Minute)
	activation := now.Add(-time.Hour)
	item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_group", SourceVersion: "v1", Status: "CREATED", TaskGUID: "guid", SourceURL: "https://example.test/source", AssigneeOpenID: "ou_b"}
	proof := repo.AbeeTodoDoneProof{Item: item}
	proof.Reaction.ActionTime = timeStringMillis(done)
	for _, scenario := range []string{"success", "patch-timeout-read-done", "patch-timeout-read-open", "readback-failed", "already-done", "reassigned", "reopened", "historical", "source-stale", "duplicate", "final-change", "window-expired", "cancel-before-send"} {
		t.Run(scenario, func(t *testing.T) {
			api := &doneCompletionAPIFake{tasks: []*larktask.Task{doneFixtureTask("todo", done.Add(-time.Second), nil), doneFixtureTask("todo", done.Add(-time.Second), nil), doneFixtureTask("done", now, &now)}}
			store := &doneCompletionStoreFake{allow: true}
			p := proof
			verify := func(context.Context, repo.AbeeTodoItem) error { return nil }
			switch scenario {
			case "patch-timeout-read-done":
				api.patchErr = errors.New("timeout")
			case "patch-timeout-read-open":
				api.patchErr = errors.New("timeout")
				api.tasks[2] = doneFixtureTask("todo", now, nil)
			case "readback-failed":
				api.tasks = api.tasks[:2]
			case "already-done":
				api.tasks[0] = doneFixtureTask("done", done, &done)
			case "reassigned":
				*api.tasks[0].Members[0].Id = "ou_c"
			case "reopened":
				value := timeStringMillis(done.Add(time.Second))
				api.tasks[0].UpdatedAt = &value
			case "historical":
				p.Reaction.ActionTime = timeStringMillis(activation.Add(-time.Second))
			case "source-stale":
				verify = func(context.Context, repo.AbeeTodoItem) error { return errors.New("source changed") }
			case "duplicate":
				store.allow = false
			case "final-change":
				value := timeStringMillis(done.Add(time.Second))
				api.tasks[1].UpdatedAt = &value
			case "window-expired":
				p.NotAfter = now.Add(-time.Second)

			}
			ctx := context.Background()
			if scenario == "cancel-before-send" {
				cancelled, cancel := context.WithCancel(ctx)
				cancel()
				ctx = cancelled
			}
			err := RunAbeeTodoDoneCompletion(ctx, store, api, p, activation, verify, func() time.Time { return now })
			switch scenario {
			case "success", "patch-timeout-read-done":
				if err != nil || api.patches != 1 || store.status != "VERIFIED" || !store.completed.Equal(now) {
					t.Fatalf("completion: patches=%d state=%s err=%v", api.patches, store.status, err)
				}
			case "window-expired", "cancel-before-send":
				if err == nil || api.patches != 0 || store.status != "INVALIDATED" {
					t.Fatal("unsent intent not invalidated", err)
				}
			case "already-done":
				if err != nil || api.patches != 0 || store.status != "OBSERVED_DONE" || !store.completed.Equal(done) {
					t.Fatal("already-done must preserve remote time", err)
				}
			case "patch-timeout-read-open", "readback-failed":
				if err == nil || api.patches != 1 || store.status != "UNKNOWN" {
					t.Fatal("unknown must not become complete", err)
				}
			default:
				if api.patches != 0 {
					t.Fatal("unsafe patch", scenario)
				}
			}
		})
	}
}

func timeStringMillis(value time.Time) string { return strconv.FormatInt(value.UnixMilli(), 10) }

func TestAbeeTodoDoneUnknownReconciliationNeverWrites(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	item := repo.AbeeTodoItem{ID: "item", TaskGUID: "guid", SourceURL: "https://example.test/source", AssigneeOpenID: "ou_b"}
	for _, state := range []string{"todo", "done"} {
		var completed *time.Time
		if state == "done" {
			completed = &now
		}
		api := &doneCompletionAPIFake{tasks: []*larktask.Task{doneFixtureTask(state, now, completed)}}
		store := &doneCompletionStoreFake{}
		if err := ReconcileAbeeTodoDoneCompletion(context.Background(), store, api, "intent", item, now); err != nil {
			t.Fatal(err)
		}
		expected := "UNKNOWN"
		if state == "done" {
			expected = "VERIFIED"
		}
		if api.patches != 0 || api.gets != 1 || store.status != expected {
			t.Fatal("reconciliation mutated task or invented completion")
		}
	}
}

func (a *doneCompletionAPIFake) ListMessageReactions(context.Context, string, int) ([]larkopenapi.MessageReaction, error) {
	return a.reactionItems, a.reactionErr
}
