package logic

import (
	"context"
	"errors"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoDeleteStoreFake struct {
	confirmed bool
	writes    int
}

func (f *abeeTodoDeleteStoreFake) FinishClaimedDelete(_ context.Context, _ repo.AbeeTodoItem, confirmed bool) (bool, error) {
	f.confirmed = confirmed
	f.writes++
	return true, nil
}

type abeeTodoTaskDeleterFake struct {
	calls int
	guid  string
	err   error
}

func (f *abeeTodoTaskDeleterFake) DeleteTodoTask(_ context.Context, guid string) error {
	f.calls++
	f.guid = guid
	return f.err
}

func TestAbeeTodoClaimedDeleteRecordsOnlyObservedResult(t *testing.T) {
	item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "abee-dev", Status: "DELETING", TaskGUID: "guid-one", Revision: 3}
	for _, scenario := range []struct {
		name       string
		requestErr error
		confirmed  bool
	}{
		{name: "confirmed", confirmed: true},
		{name: "response lost", requestErr: errors.New("connection reset")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			store := &abeeTodoDeleteStoreFake{}
			sender := &abeeTodoTaskDeleterFake{err: scenario.requestErr}
			err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item)
			if (err == nil) != (scenario.requestErr == nil) || sender.calls != 1 || sender.guid != item.TaskGUID ||
				store.writes != 1 || store.confirmed != scenario.confirmed {
				t.Fatalf("err=%v sender=%+v store=%+v", err, sender, store)
			}
		})
	}
	store := &abeeTodoDeleteStoreFake{}
	sender := &abeeTodoTaskDeleterFake{}
	item.TaskGUID = ""
	if err := RunAbeeTodoClaimedDelete(context.Background(), store, sender, item); err == nil || sender.calls != 0 || store.writes != 0 {
		t.Fatalf("unidentified task was sent: err=%v sender=%+v store=%+v", err, sender, store)
	}
}

func (f *abeeTodoDeleteStoreFake) PrepareClaimedDelete(context.Context, repo.AbeeTodoItem, *time.Time) (bool, error) {
	return true, nil
}
func (f *abeeTodoDeleteStoreFake) DeferUnsentDelete(context.Context, repo.AbeeTodoItem) (bool, error) {
	return true, nil
}
func (f *abeeTodoTaskDeleterFake) GetTodoTask(_ context.Context, guid string) (*larktask.Task, error) {
	status := "todo"
	return &larktask.Task{Guid: &guid, Status: &status}, nil
}
