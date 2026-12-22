package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type todoQueryRowsFake struct {
	items []repo.AbeeTodoItem
	got   repo.AbeeTodoQueryFilter
}

func (f *todoQueryRowsFake) ListQueryCandidates(_ context.Context, in repo.AbeeTodoQueryFilter) ([]repo.AbeeTodoItem, repo.AbeeTodoStatusCursor, bool, error) {
	f.got = in
	return f.items, repo.AbeeTodoStatusCursor{}, false, nil
}

type todoQueryRemoteFake struct {
	calls  int
	status string
	err    error
	task   *larktask.Task
}

func (f *todoQueryRemoteFake) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	f.calls++
	if f.task != nil {
		return f.task, nil
	}
	if f.err != nil {
		return nil, f.err
	}
	id, kind, role := "ou_me", "user", "assignee"
	return &larktask.Task{Guid: &guid, Status: &f.status, Members: []*larktask.Member{{Id: &id, Type: &kind, Role: &role}}}, nil
}
func TestAbeeTodoQueryUsesRemoteFactsAndPreservesUnknownAndCancellation(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	for _, tc := range []struct {
		local, remote, want string
		fail                bool
		calls               int
	}{{"FULFILLED", "", "fulfilled", false, 0}, {"PENDING", "", "queued", false, 0}, {"CANCELLED", "done", "cancelled", false, 0}, {"DELETE_UNKNOWN", "done", "cancel_pending", false, 0}, {"CREATE_UNKNOWN", "done", "create_unknown", false, 0}, {"PRECHECK_BLOCKED", "", "needs_recheck", false, 0}, {"CREATED", "done", "done", false, 1}, {"COMPLETED", "todo", "todo", false, 1}, {"COMPLETED", "done", "unverified", true, 1}} {
		t.Run(tc.local+tc.want, func(t *testing.T) {
			rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "debug", Status: tc.local, TaskGUID: "guid", DueDate: "2026-10-21", Summary: "整理验收"}}}
			remote := &todoQueryRemoteFake{status: tc.remote}
			if tc.fail {
				remote.err = errors.New("unavailable")
			}
			result, err := readAbeeTodoQueryPage(context.Background(), scope, rows, remote, repo.AbeeTodoStatusCursor{}, 10, now)
			if err != nil || (tc.fail && (len(result.Items) != 0 || result.UnverifiedCount != 1) || !tc.fail && (len(result.Items) != 1 || result.Items[0].Status != tc.want)) || remote.calls != tc.calls || rows.got.AssigneeOpenID != "ou_me" || !rows.got.IncludeDebug {
				t.Fatalf("result=%+v calls=%d err=%v", result, remote.calls, err)
			}
		})
	}
}
func TestAbeeTodoQueryRejectsRowsOutsideAuthorizedScope(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	for _, change := range []func(*repo.AbeeTodoItem){func(i *repo.AbeeTodoItem) { i.ChatID = "oc_other" }, func(i *repo.AbeeTodoItem) { i.AssigneeOpenID = "ou_other" }, func(i *repo.AbeeTodoItem) { i.MembershipGeneration = 2 }, func(i *repo.AbeeTodoItem) { i.AppID = "other" }, func(i *repo.AbeeTodoItem) { i.Environment = "prod" }} {
		item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "PENDING"}
		change(&item)
		remote := &todoQueryRemoteFake{}
		if _, err := readAbeeTodoQueryPage(context.Background(), scope, &todoQueryRowsFake{items: []repo.AbeeTodoItem{item}}, remote, repo.AbeeTodoStatusCursor{}, 10, now); err == nil || remote.calls != 0 {
			t.Fatal("out-of-scope row escaped")
		}
	}
}

func TestAbeeTodoQueryUsesCurrentRemoteAssigneeAndDeadline(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	for _, tc := range []struct {
		name, local, remote string
		want                int
	}{{"assigned to me remotely", "ou_other", "ou_me", 1}, {"assigned away remotely", "ou_me", "ou_other", 0}} {
		t.Run(tc.name, func(t *testing.T) {
			rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: tc.local, RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "CREATED", TaskGUID: "guid", DueDate: "2026-10-21"}}}
			guid, status, kind, role := "guid", "todo", "user", "assignee"
			millis := "1792654200000"
			allDay := false
			remote := &todoQueryRemoteFake{task: &larktask.Task{Guid: &guid, Status: &status, Members: []*larktask.Member{{Id: &tc.remote, Type: &kind, Role: &role}}, Due: &larktask.Due{Timestamp: &millis, IsAllDay: &allDay}}}
			got, err := readAbeeTodoQueryPage(context.Background(), scope, rows, remote, repo.AbeeTodoStatusCursor{}, 10, now)
			if err != nil || len(got.Items) != tc.want {
				t.Fatalf("current assignment lost %+v %v", got, err)
			}
			if tc.want == 1 && (got.Items[0].AssigneeOpenID != "ou_me" || got.Items[0].DueAt == nil || got.Items[0].DueAt.UnixMilli() != 1792654200000 || !got.Items[0].DeadlineVerified) {
				t.Fatalf("stale local metadata used %+v", got.Items[0])
			}
		})
	}
}

func TestAbeeTodoPrivateQueryDoesNotExposeUnverifiedRemoteCandidates(t *testing.T) {
	now := time.Now()
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", assignee: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	rows := &todoQueryRowsFake{items: []repo.AbeeTodoItem{{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_other", RecognizedAt: now.Add(-time.Minute), RunKind: "daily", Status: "CREATED", TaskGUID: "guid", Summary: "unverified candidate"}}}
	for _, remote := range []*todoQueryRemoteFake{{err: errors.New("read unavailable")}, {task: &larktask.Task{Guid: ptrTodoString("guid"), Status: ptrTodoString("todo")}}} {
		got, err := readAbeeTodoQueryPage(context.Background(), scope, rows, remote, repo.AbeeTodoStatusCursor{}, 10, now)
		if err != nil || len(got.Items) != 0 || got.UnverifiedCount != 1 {
			t.Fatalf("unverified ownership exposed: %+v %v", got, err)
		}
	}
}

func TestAbeeTodoQueryPublishesRemoteCompletionAndExplicitLocalClock(t *testing.T) {
	now := time.Date(2026, 10, 26, 16, 58, 0, 0, time.UTC)
	scope := abeeTodoQueryScope{environment: "test", appID: "app", actor: "ou_me", messageID: "om_ask", groups: []repo.AbeeDailyChatCandidate{{ChatID: "oc_a", Generation: 1}}, cutoff: now}
	row := repo.AbeeTodoItem{ID: "one", Environment: "test", AppID: "app", ChatID: "oc_a", MembershipGeneration: 1, AssigneeOpenID: "ou_me", RecognizedAt: now.Add(-time.Hour), RunKind: "debug", Status: "COMPLETED", TaskGUID: "guid", CreateAfter: time.Date(2026, 10, 26, 15, 44, 55, 0, time.UTC)}
	for _, tc := range []struct {
		name, status, stamp string
		want                bool
	}{
		{"confirmed completion", "done", "1793029880000", true},
		{"missing completion is not check time", "done", "", false},
		{"reopened task does not inherit completion", "todo", "1793029880000", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := &todoQueryRemoteFake{task: &larktask.Task{Guid: strPtr("guid"), Status: &tc.status, CompletedAt: &tc.stamp}}
			got, err := readAbeeTodoQueryPage(context.Background(), scope, &todoQueryRowsFake{items: []repo.AbeeTodoItem{row}}, remote, repo.AbeeTodoStatusCursor{}, 10, now)
			if err != nil || len(got.Items) != 1 {
				t.Fatalf("%+v %v", got, err)
			}
			raw, _ := json.Marshal(got.Items[0])
			var wire map[string]any
			_ = json.Unmarshal(raw, &wire)
			if tc.want && wire["completed_at"] != "2026-10-26T23:51:20+08:00" {
				t.Fatalf("actual remote completion missing: %s", raw)
			}
			if !tc.want && wire["completed_at"] != nil {
				t.Fatalf("completion inferred for missing/reopened remote: %s", raw)
			}
			if wire["create_after"] != "2026-10-26T23:44:55+08:00" || !strings.HasSuffix(wire["checked_at"].(string), "+08:00") {
				t.Fatalf("query timestamps require explicit local offset: %s", raw)
			}
		})
	}
}
