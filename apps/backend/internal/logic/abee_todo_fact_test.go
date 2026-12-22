package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type fakeAbeeTodoTaskGetter struct {
	task *larktask.Task
	err  error
	guid string
}

func (f *fakeAbeeTodoTaskGetter) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	f.guid = guid
	return f.task, f.err
}

func TestReadAbeeTodoTaskFactUsesRemoteStatus(t *testing.T) {
	done, when := "done", "1792454400000"
	getter := &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-1"), Status: &done, CompletedAt: &when}}
	fact, err := ReadAbeeTodoTaskFact(context.Background(), getter, "task-1", time.Unix(100, 0))
	if err != nil || fact.Status != AbeeTodoRemoteDone || fact.CompletedAt.UnixMilli() != 1792454400000 || fact.TaskGUID != "task-1" || getter.guid != "task-1" {
		t.Fatalf("remote fact=%+v err=%v", fact, err)
	}
	open := "todo"
	getter.task = &larktask.Task{Guid: strPtr("task-1"), Status: &open}
	fact, err = ReadAbeeTodoTaskFact(context.Background(), getter, "task-1", time.Unix(200, 0))
	if err != nil || fact.Status != AbeeTodoRemoteOpen || !fact.CompletedAt.IsZero() || fact.CheckedAt.Unix() != 200 {
		t.Fatalf("reopened remote fact=%+v err=%v", fact, err)
	}
}

func TestReadAbeeTodoTaskFactRejectsUnverifiableResponses(t *testing.T) {
	for _, task := range []*larktask.Task{nil, {}, {Guid: strPtr("wrong"), Status: strPtr("done")}, {Guid: strPtr("task-1"), Status: strPtr("other")}, {Guid: strPtr("task-1"), Status: strPtr("done"), CompletedAt: strPtr("bad")}} {
		getter := &fakeAbeeTodoTaskGetter{task: task}
		if _, err := ReadAbeeTodoTaskFact(context.Background(), getter, "task-1", time.Now()); err == nil {
			t.Fatalf("accepted unverifiable task=%+v", task)
		}
	}
	getter := &fakeAbeeTodoTaskGetter{err: errors.New("lark unavailable")}
	if _, err := ReadAbeeTodoTaskFact(context.Background(), getter, "task-1", time.Now()); err == nil {
		t.Fatal("masked remote failure as open")
	}
	getter.guid = ""
	if _, err := ReadAbeeTodoTaskFact(context.Background(), getter, "", time.Now()); err == nil || getter.guid != "" {
		t.Fatal("accepted empty GUID")
	}
}

func strPtr(value string) *string { return &value }
