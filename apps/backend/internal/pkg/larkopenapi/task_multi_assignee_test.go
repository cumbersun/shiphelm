package larkopenapi

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

func TestCreateTodoTaskMultipleOwnersUsesOneIntentAndOneTask(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		var got larktask.InputTask
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.Mode == nil || *got.Mode != 1 {
			t.Fatal("shared task must require all owners to finish")
		}
		var ids []string
		for _, m := range got.Members {
			if m.Id == nil || m.Role == nil || *m.Role != "assignee" || m.Type == nil || *m.Type != "user" {
				t.Fatalf("invalid assignee: %+v", m)
			}
			ids = append(ids, *m.Id)
		}
		if !reflect.DeepEqual(ids, []string{"ou_a", "ou_b"}) || got.ClientToken == nil || *got.ClientToken != "same-intent" {
			t.Fatalf("lost shared owners or intent: %+v", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"one-task"}}}`))
	})
	task, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "共同核对排期", AssigneeOpenIDs: []string{"ou_b", "ou_a", "ou_b"}, DueUnixMillis: 1792454400000, SourceURL: "https://example.com/source", ClientToken: "same-intent", Extra: "one-item"})
	if err != nil || task == nil || task.Guid == nil || *task.Guid != "one-task" || calls != 1 {
		t.Fatalf("calls=%d task=%+v err=%v", calls, task, err)
	}
}

func TestCreateTodoTaskRejectsConflictingOwnerRepresentations(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid owner list reached downstream") })
	for _, owners := range [][]string{{"ou_b"}, {"ou_a", ""}, {"ou_a", "someone"}} {
		_, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "核对", AssigneeOpenID: "ou_a", AssigneeOpenIDs: owners, DueUnixMillis: 1792454400000, SourceURL: "https://example.com/source", ClientToken: "intent", Extra: "item"})
		if err == nil {
			t.Fatalf("accepted inconsistent identities %v", owners)
		}
	}
}
