package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeTodoTaskReaderFake struct {
	task   *larktask.Task
	err    error
	calls  int
	onRead func()
}

func (f *abeeTodoTaskReaderFake) GetTodoTask(_ context.Context, _ string) (*larktask.Task, error) {
	f.calls++
	if f.onRead != nil {
		f.onRead()
	}
	return f.task, f.err
}

func TestAbeeTodoUnknownReconcileRequiresExactRemoteIdentity(t *testing.T) {
	guid, itemID, sourceURL := "guid-one", "item-one", "https://applink.feishu.cn/client/chat/open?openChatId=oc_one&message_position=12"
	matching := &larktask.Task{Guid: &guid, Extra: &itemID,
		Origin: &larktask.Origin{Href: &larktask.Href{Url: &sourceURL}}}
	base := repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "abee-dev", Status: "CREATE_UNKNOWN",
		SourceURL: sourceURL, CreateToken: "stable-token", Revision: 3}
	for _, scenario := range []struct {
		name       string
		status     string
		task       *larktask.Task
		readErr    error
		wantStatus string
		wantAction AbeeTodoAction
		wantErr    bool
	}{
		{name: "create found", task: matching, wantStatus: "CREATED"},
		{name: "cancelled create found", status: "CANCEL_PENDING", task: matching, wantStatus: "CANCEL_PENDING", wantAction: AbeeTodoActionDelete},
		{name: "read unavailable", readErr: errors.New("permission denied"), wantStatus: "CREATE_UNKNOWN", wantErr: true},
		{name: "missing remote", wantStatus: "CREATE_UNKNOWN", wantErr: true},
		{name: "wrong extra", task: &larktask.Task{Guid: &guid, Extra: ptrTodoString("other"), Origin: matching.Origin}, wantStatus: "CREATE_UNKNOWN", wantErr: true},
		{name: "wrong origin", task: &larktask.Task{Guid: &guid, Extra: &itemID, Origin: &larktask.Origin{Href: &larktask.Href{Url: ptrTodoString("https://example.com/other")}}}, wantStatus: "CREATE_UNKNOWN", wantErr: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			item := base
			if scenario.status != "" {
				item.Status = scenario.status
			}
			store := &abeeTodoCreateStoreFake{item: item}
			reader := &abeeTodoTaskReaderFake{task: scenario.task, err: scenario.readErr}
			action, err := ReconcileAbeeTodoUnknownByGUID(context.Background(), store, reader, itemID, "test", "abee-dev", guid)
			if (err != nil) != scenario.wantErr || action != scenario.wantAction ||
				store.item.Status != scenario.wantStatus || reader.calls != 1 {
				t.Fatalf("action=%q err=%v item=%+v reader=%+v", action, err, store.item, reader)
			}
			if !scenario.wantErr && store.item.TaskGUID != guid {
				t.Fatalf("matched GUID was not persisted: %+v", store.item)
			}
		})
	}
	store := &abeeTodoCreateStoreFake{item: repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "abee-dev", Status: "CREATE_UNKNOWN", Revision: 3}}
	reader := &abeeTodoTaskReaderFake{task: matching}
	if _, err := ReconcileAbeeTodoUnknownByGUID(context.Background(), store, reader, itemID, "test", "abee-dev", guid); err == nil || reader.calls != 0 {
		t.Fatalf("missing frozen origin reached remote read: err=%v reader=%+v", err, reader)
	}
	requestCtx, stop := context.WithCancel(context.Background())
	store = &abeeTodoCreateStoreFake{item: base, requireLive: true}
	reader = &abeeTodoTaskReaderFake{task: matching, onRead: stop}
	if _, err := ReconcileAbeeTodoUnknownByGUID(requestCtx, store, reader, itemID, "test", "abee-dev", guid); err != nil || store.item.Status != "CREATED" {
		t.Fatalf("cancelled read context lost verified GUID: item=%+v err=%v", store.item, err)
	}
}

func ptrTodoString(value string) *string { return &value }
