package logic

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type todoEditStoreFake struct {
	dispatched, finished, deferred int
	allow                          bool
	deferErr                       error
}

func (f *todoEditStoreFake) MarkSourceEditDispatch(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error) {
	f.dispatched++
	return f.allow, nil
}
func (f *todoEditStoreFake) FinishSourceEdit(context.Context, repo.AbeeTodoEditIntent, time.Duration) (bool, error) {
	f.finished++
	return true, nil
}
func (f *todoEditStoreFake) DeferSourceEdit(context.Context, repo.AbeeTodoEditIntent, string) (bool, error) {
	f.deferred++
	return true, f.deferErr
}

type todoEditAPIFake struct {
	task           *larktask.Task
	reads, patches int
	patch          larkopenapi.TodoTaskPatch
	err            error
	onRead         func(int)
	store          *todoEditStoreFake
}

func (f *todoEditAPIFake) GetTodoTask(context.Context, string) (*larktask.Task, error) {
	f.reads++
	if f.onRead != nil {
		f.onRead(f.reads)
	}
	return f.task, nil
}
func (f *todoEditAPIFake) UpdateTodoTask(_ context.Context, guid string, p larkopenapi.TodoTaskPatch) (*larktask.Task, error) {
	if f.store.dispatched != 1 {
		panic("PATCH before durable intent")
	}
	f.patches++
	f.patch = p
	if f.err != nil {
		return nil, f.err
	}
	if p.Summary != nil {
		f.task.Summary = p.Summary
	}
	if p.Description != nil {
		f.task.Description = p.Description
	}
	if p.DueUnixMillis != nil {
		f.task.Due = &larktask.Due{Timestamp: strPtr(strconv.FormatInt(*p.DueUnixMillis, 10)), IsAllDay: ptrTodoBool(!p.DueHasTime)}
	}
	return f.task, nil
}
func ptrTodoBool(b bool) *bool { return &b }
func todoEditFixture() (repo.AbeeTodoEditIntent, *todoEditStoreFake, *todoEditAPIFake) {
	before := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_group", SourceMessageID: "om_source", SourceVersion: "v1", TaskGUID: "guid", SourceURL: "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&message_position=1", Status: "CREATED", AssigneeOpenID: "ou_owner", Summary: "旧范围", Description: "原描述", DueDate: "2026-10-25"}
	after := before
	after.Summary = "新范围仅移动端"
	after.Description = "Web不纳入"
	after.SourceVersion = "v2"
	at := time.Date(2026, 10, 26, 4, 30, 0, 0, time.UTC)
	after.DueDate = "2026-10-26"
	after.DueAt = &at
	oldDue, _ := time.Parse(time.DateOnly, before.DueDate)
	task := &larktask.Task{Guid: strPtr(before.TaskGUID), Extra: strPtr(before.ID), Summary: strPtr(before.Summary), Description: strPtr(before.Description), Status: strPtr("todo"), UpdatedAt: strPtr(strconv.FormatInt(time.Now().Add(-time.Minute).UnixMilli(), 10)), Origin: &larktask.Origin{Href: &larktask.Href{Url: strPtr(before.SourceURL)}}, Members: []*larktask.Member{{Id: strPtr("ou_owner"), Role: strPtr("assignee"), Type: strPtr("user")}}, Due: &larktask.Due{Timestamp: strPtr(strconv.FormatInt(oldDue.UnixMilli(), 10)), IsAllDay: ptrTodoBool(true)}}
	store := &todoEditStoreFake{allow: true}
	return repo.AbeeTodoEditIntent{ID: "edit", ItemID: before.ID, Environment: "test", AppID: "app", Status: "PRECHECKING", Before: before, After: after}, store, &todoEditAPIFake{task: task, store: store}
}
func TestAbeeTodoSourceEditOnlyPatchesOriginalTaskAndVerifies(t *testing.T) {
	i, s, a := todoEditFixture()
	if e := RunAbeeTodoSourceEdit(context.Background(), s, a, i, func(context.Context) error { return nil }, time.Minute, time.Now); e != nil {
		t.Fatal(e)
	}
	if a.patches != 1 || a.reads != 3 || s.finished != 1 || a.patch.DueUnixMillis == nil || !a.patch.DueHasTime || *a.patch.DueUnixMillis != i.After.DueAt.UnixMilli() {
		t.Fatalf("patch/read/commit %d/%d/%d", a.patches, a.reads, s.finished)
	}
}
func TestAbeeTodoSourceEditUnknownNeverPatches(t *testing.T) {
	for _, matching := range []bool{false, true} {
		i, s, a := todoEditFixture()
		i.Status = "PATCH_UNKNOWN"
		if matching {
			a.task.Summary = strPtr(i.After.Summary)
			a.task.Description = strPtr(i.After.Description)
			a.task.Due = &larktask.Due{Timestamp: strPtr(strconv.FormatInt(i.After.DueAt.UnixMilli(), 10)), IsAllDay: ptrTodoBool(false)}
		}
		e := RunAbeeTodoSourceEdit(context.Background(), s, a, i, nil, time.Minute, time.Now)
		if (e == nil) != matching || a.patches != 0 || s.dispatched != 0 || (s.finished == 1) != matching {
			t.Fatalf("unknown matching=%v err=%v", matching, e)
		}
	}
}
func TestAbeeTodoSourceEditFailureOrDriftCannotWrite(t *testing.T) {
	for _, kind := range []string{"source_changed", "owner_changed", "remote_fields_changed", "between_reads", "dispatch_lost", "patch_timeout"} {
		t.Run(kind, func(t *testing.T) {
			i, s, a := todoEditFixture()
			verify := func(context.Context) error { return nil }
			switch kind {
			case "source_changed":
				verify = func(context.Context) error { return errors.New("source changed") }
			case "owner_changed":
				a.task.Members[0].Id = strPtr("ou_other")
			case "remote_fields_changed":
				a.task.Summary = strPtr("manual task edit")
			case "between_reads":
				a.onRead = func(n int) {
					if n == 2 {
						a.task.UpdatedAt = strPtr(strconv.FormatInt(time.Now().UnixMilli(), 10))
					}
				}
			case "dispatch_lost":
				s.allow = false
			case "patch_timeout":
				a.err = context.DeadlineExceeded
			}
			e := RunAbeeTodoSourceEdit(context.Background(), s, a, i, verify, time.Minute, time.Now)
			want := 0
			if kind == "patch_timeout" {
				want = 1
			}
			if e == nil || a.patches != want || s.finished != 0 {
				t.Fatalf("kind=%s err=%v writes=%d commit=%d", kind, e, a.patches, s.finished)
			}
		})
	}
}

func TestAbeeTodoSourceEditPropagatesDeferredAuditFailure(t *testing.T) {
	for _, finalRead := range []bool{false, true} {
		i, s, a := todoEditFixture()
		sentinel := errors.New("audit unavailable")
		s.deferErr = sentinel
		if finalRead {
			a.onRead = func(n int) {
				if n == 2 {
					a.task.Summary = strPtr("manual change")
				}
			}
		} else {
			a.task.Summary = strPtr("manual change")
		}
		err := RunAbeeTodoSourceEdit(context.Background(), s, a, i, func(context.Context) error { return nil }, time.Minute, time.Now)
		if !errors.Is(err, sentinel) || a.patches != 0 || s.deferred != 1 {
			t.Fatalf("audit failure hidden: %v patch=%d deferred=%d", err, a.patches, s.deferred)
		}
	}
}
