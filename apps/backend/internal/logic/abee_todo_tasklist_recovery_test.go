package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"testing"
)

type todoRecoveryReaderFake struct {
	tasks  []*larktask.Task
	err    error
	calls  int
	remote *larktask.Task
}

func (f *todoRecoveryReaderFake) ListTodoTasklistTasks(context.Context, string, int) ([]*larktask.Task, error) {
	f.calls++
	return f.tasks, f.err
}
func (f *todoRecoveryReaderFake) GetTodoTask(context.Context, string) (*larktask.Task, error) {
	return f.remote, nil
}
func TestAbeeTodoTasklistRecoveryFindsOnlyExactFrozenIdentity(t *testing.T) {
	id, guid, origin := "item-one", "guid-one", "https://example.com/source/one"
	task := &larktask.Task{Guid: &guid, Extra: &id, Origin: &larktask.Origin{Href: &larktask.Href{Url: &origin}}}
	for _, tc := range []struct {
		name, status string
		tasks        []*larktask.Task
		err          error
		want         string
		bad          bool
	}{
		{name: "lost response found", tasks: []*larktask.Task{task}, want: "CREATED"},
		{name: "recall while response lost", status: "CANCEL_PENDING", tasks: []*larktask.Task{task}, want: "CANCEL_PENDING"},
		{name: "empty list is not absence", want: "CREATE_UNKNOWN"},
		{name: "incomplete pagination", err: errors.New("page two unavailable"), want: "CREATE_UNKNOWN", bad: true},
		{name: "wrong source", tasks: []*larktask.Task{{Guid: &guid, Extra: &id, Origin: &larktask.Origin{Href: &larktask.Href{Url: ptrTodoString("https://example.com/other")}}}}, want: "CREATE_UNKNOWN"},
		{name: "duplicate local identity", tasks: []*larktask.Task{task, {Guid: ptrTodoString("other-guid"), Extra: &id, Origin: task.Origin}}, want: "CREATE_UNKNOWN", bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := tc.status
			if status == "" {
				status = "CREATE_UNKNOWN"
			}
			item := repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "abee-dev", Status: status, SourceURL: origin, CreateToken: "original-token", RecoveryTasklistGUID: "d300a75f-c56a-4be9-80d1-e47653028ceb", Revision: 3}
			store := &abeeTodoCreateStoreFake{item: item}
			reader := &todoRecoveryReaderFake{tasks: tc.tasks, err: tc.err, remote: task}
			_, err := ReconcileAbeeTodoUnknownFromTasklist(context.Background(), store, reader, item)
			if (err != nil) != tc.bad || store.item.Status != tc.want || store.item.CreateToken != "original-token" {
				t.Fatalf("status=%s err=%v", store.item.Status, err)
			}
			if tc.want == "CREATED" && store.item.TaskGUID != guid {
				t.Fatal("original GUID not recovered")
			}
		})
	}
}

type tasklistTickStore struct {
	abeeTodoTaskTickStoreFake
	unknown []repo.AbeeTodoItem
}

func (f *tasklistTickStore) ClaimTasklistUnknownCreates(context.Context, string, string, int, int) ([]repo.AbeeTodoItem, error) {
	return f.unknown, nil
}

type tasklistTickSender struct {
	abeeTodoTaskTickSenderFake
	todoRecoveryReaderFake
}

func TestAbeeTodoTaskTickRecoversUnknownWithCreationDisabledWithoutPost(t *testing.T) {
	id, guid, origin := "local-id", "existing-remote", "https://example.com/source"
	item := repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "abee-dev", Status: "CREATE_UNKNOWN", SourceURL: origin, CreateToken: "unchanged", RecoveryTasklistGUID: "d300a75f-c56a-4be9-80d1-e47653028ceb", Revision: 4}
	task := &larktask.Task{Guid: &guid, Extra: &id, Origin: &larktask.Origin{Href: &larktask.Href{Url: &origin}}}
	store := &tasklistTickStore{unknown: []repo.AbeeTodoItem{item}}
	store.abeeTodoCreateStoreFake.item = item
	sender := &tasklistTickSender{todoRecoveryReaderFake: todoRecoveryReaderFake{tasks: []*larktask.Task{task}, remote: task}}
	_, err := RunAbeeTodoTaskTick(context.Background(), store, sender, nil, AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", CleanupEnabled: true, LeaseSeconds: 120, RecoveryTasklistGUID: item.RecoveryTasklistGUID})
	if err != nil || store.item.Status != "CREATED" || store.item.TaskGUID != guid || sender.created != 0 || store.item.CreateToken != "unchanged" {
		t.Fatalf("recovery missed: item=%+v post=%d err=%v", store.item, sender.created, err)
	}
}

func (f *tasklistTickSender) GetTodoTask(ctx context.Context, guid string) (*larktask.Task, error) {
	return f.todoRecoveryReaderFake.GetTodoTask(ctx, guid)
}

func TestAbeeTodoTasklistRecoveryFailurePreservesUnknownAndExistingCleanup(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "unknown", Environment: "test", AppID: "abee-dev", Status: "CREATE_UNKNOWN", SourceURL: "https://example.com/source", CreateToken: "same", RecoveryTasklistGUID: "d300a75f-c56a-4be9-80d1-e47653028ceb", Revision: 4}
	store := &tasklistTickStore{unknown: []repo.AbeeTodoItem{item}}
	store.item = item
	store.deletes = []repo.AbeeTodoItem{{ID: "existing", Environment: "test", AppID: "abee-dev", Status: "DELETING", TaskGUID: "known", Revision: 4}}
	task := &larktask.Task{Guid: ptrTodoString("known"), Status: ptrTodoString("todo")}
	sender := &tasklistTickSender{todoRecoveryReaderFake: todoRecoveryReaderFake{err: errors.New("list denied"), remote: task}}
	_, err := RunAbeeTodoTaskTick(context.Background(), store, sender, nil, AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", CleanupEnabled: true, LeaseSeconds: 120, RecoveryTasklistGUID: item.RecoveryTasklistGUID})
	if err == nil || store.item.Status != "CREATE_UNKNOWN" || sender.deleted != 1 || sender.created != 0 {
		t.Fatalf("recovery failure corrupted independent cleanup: deleted=%d post=%d status=%s err=%v", sender.deleted, sender.created, store.item.Status, err)
	}
}
