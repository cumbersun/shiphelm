package larkopenapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"testing"

	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

func TestCreateTodoTaskContract(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/open-apis/task/v2/tasks" || r.URL.Query().Get("user_id_type") != "open_id" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		var got larktask.InputTask
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if got.Summary == nil || *got.Summary != "核对日报" || got.ClientToken == nil || *got.ClientToken != "stable-intent" || got.Extra == nil || *got.Extra != "todo-1" {
			t.Errorf("missing task identity: %+v", got)
		}
		if got.Due == nil || got.Due.Timestamp == nil || *got.Due.Timestamp != "1792454400000" || got.Due.IsAllDay == nil || !*got.Due.IsAllDay {
			t.Errorf("invalid all-day deadline: %+v", got.Due)
		}
		if len(got.Members) != 1 || *got.Members[0].Id != "ou_owner" || *got.Members[0].Role != "assignee" || *got.Members[0].Type != "user" {
			t.Errorf("invalid member mapping: %+v", got.Members)
		}
		if got.Origin == nil || got.Origin.Href == nil || *got.Origin.Href.Url != "https://example.com/source/om_source" || got.CompletedAt != nil {
			t.Errorf("invalid source/completion: %+v", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"task-1","completed_at":"0","summary":"核对日报"}}}`))
	})
	got, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "核对日报", Description: "对象与要点", AssigneeOpenID: "ou_owner", DueUnixMillis: 1792454400000, SourceURL: "https://example.com/source/om_source", ClientToken: "stable-intent", Extra: "todo-1"})
	if err != nil || got == nil || got.Guid == nil || *got.Guid != "task-1" {
		t.Fatalf("task=%+v err=%v", got, err)
	}
}

func TestUpdateTodoTaskCannotCompleteOrRecreateTask(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/open-apis/task/v2/tasks/task-1" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		var got larktask.PatchTaskReqBody
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got.UpdateFields, []string{"summary"}) || got.Task.Summary == nil || *got.Task.Summary != "更新说明" || got.Task.Description != nil || got.Task.Due != nil || got.Task.CompletedAt != nil || got.Task.Members != nil || got.Task.ClientToken != nil || got.Task.Origin != nil {
			t.Errorf("unsafe update: %+v", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"task-1"}}}`))
	})
	summary := "更新说明"
	if _, err := c.UpdateTodoTask(context.Background(), "task-1", TodoTaskPatch{Summary: &summary}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateTodoTaskRejectsEmptyPatchBeforeSending(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("empty update reached Lark: %s %s", r.Method, r.URL)
	})
	if _, err := c.UpdateTodoTask(context.Background(), "task-1", TodoTaskPatch{}); err == nil {
		t.Fatal("accepted empty update")
	}
}

func TestUpdateTodoTaskPreservesExplicitTimedDeadline(t *testing.T) {
	due := int64(1793100600000)
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var got larktask.PatchTaskReqBody
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if r.Method != http.MethodPatch || r.URL.Path != "/open-apis/task/v2/tasks/task-1" || !reflect.DeepEqual(got.UpdateFields, []string{"due"}) || got.Task.Due == nil || got.Task.Due.Timestamp == nil || *got.Task.Due.Timestamp != "1793100600000" || got.Task.Due.IsAllDay == nil || *got.Task.Due.IsAllDay || got.Task.Members != nil || got.Task.CompletedAt != nil || got.Task.ClientToken != nil || got.Task.Origin != nil {
			t.Fatalf("timed edit lost deadline or changed task identity: %+v", got)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"task-1"}}}`))
	})
	if _, err := c.UpdateTodoTask(context.Background(), "task-1", TodoTaskPatch{DueUnixMillis: &due, DueHasTime: true}); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateTodoTaskOnlyPatchesDueOrClearsDescription(t *testing.T) {
	due := int64(1792454400000)
	empty := ""
	for _, tc := range []struct {
		name   string
		patch  TodoTaskPatch
		fields []string
	}{
		{name: "due", patch: TodoTaskPatch{DueUnixMillis: &due}, fields: []string{"due"}},
		{name: "clear description", patch: TodoTaskPatch{Description: &empty}, fields: []string{"description"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				var got larktask.PatchTaskReqBody
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got.UpdateFields, tc.fields) || got.Task.Summary != nil || got.Task.Members != nil || got.Task.CompletedAt != nil {
					t.Errorf("changed unrelated task fields: %+v", got)
				}
				if tc.name == "due" && (got.Task.Due == nil || *got.Task.Due.Timestamp != "1792454400000" || !*got.Task.Due.IsAllDay || got.Task.Description != nil) {
					t.Errorf("wrong all-day due patch: %+v", got.Task)
				}
				if tc.name == "clear description" && (got.Task.Description == nil || *got.Task.Description != "" || got.Task.Due != nil) {
					t.Errorf("wrong description patch: %+v", got.Task)
				}
				_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"task-1"}}}`))
			})
			if _, err := c.UpdateTodoTask(context.Background(), "task-1", tc.patch); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTodoTaskReadDeleteAndAssigneeContracts(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		run          func(*Client) error
	}{
		{http.MethodGet, "/open-apis/task/v2/tasks/task-1", func(c *Client) error {
			task, err := c.GetTodoTask(context.Background(), "task-1")
			if err == nil && (task.CompletedAt == nil || *task.CompletedAt != "1792454400000" ||
				task.Extra == nil || *task.Extra != "item-one" || task.Origin == nil || task.Origin.Href == nil ||
				task.Origin.Href.Url == nil || *task.Origin.Href.Url != "https://example.com/source/om_source") {
				t.Error("completion or identity not preserved")
			}
			return err
		}},
		{http.MethodDelete, "/open-apis/task/v2/tasks/task-1", func(c *Client) error { return c.DeleteTodoTask(context.Background(), "task-1") }},
		{http.MethodPost, "/open-apis/task/v2/tasks/task-1/add_members", func(c *Client) error {
			return c.AddTodoAssignee(context.Background(), "task-1", "ou_new", "member-intent")
		}},
		{http.MethodPost, "/open-apis/task/v2/tasks/task-1/remove_members", func(c *Client) error { return c.RemoveTodoAssignee(context.Background(), "task-1", "ou_old") }},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != tc.path || r.URL.Query().Get("user_id_type") != "open_id" {
					t.Errorf("request=%s %s", r.Method, r.URL)
				}
				if r.Method == http.MethodPost {
					var body larktask.AddMembersTaskReqBody
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if len(body.Members) != 1 || *body.Members[0].Role != "assignee" {
						t.Errorf("members=%+v", body.Members)
					}
				}
				_, _ = w.Write([]byte(`{"code":0,"data":{"task":{"guid":"task-1","completed_at":"1792454400000","extra":"item-one","origin":{"href":{"url":"https://example.com/source/om_source"}}}}}`))
			})
			if err := tc.run(c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTodoTaskRejectsErrorAndMissingTaskReceipts(t *testing.T) {
	for _, body := range []string{`{"code":99991672,"msg":"no permission"}`, `{"code":0,"data":{}}`, `{"data":{"task":{"guid":"task-1"}}}`, `not json`} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) })
		if _, err := c.GetTodoTask(context.Background(), "task-1"); err == nil {
			t.Fatalf("accepted %s", body)
		}
	}
}

func TestTodoTaskRejectsInvalidInputBeforeSending(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid input reached Lark: %s %s", r.Method, r.URL)
	})
	for _, run := range []func() error{
		func() error { _, err := c.CreateTodoTask(context.Background(), TodoTaskInput{}); return err },
		func() error {
			_, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "待办", DueUnixMillis: 1})
			return err
		},
		func() error {
			_, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "待办", DueUnixMillis: 1, ClientToken: "intent", Extra: "id", AssigneeOpenID: "ou_owner", SourceURL: "javascript:alert(1)"})
			return err
		},
		func() error { _, err := c.GetTodoTask(context.Background(), ""); return err },
		func() error { return c.DeleteTodoTask(context.Background(), " ") },
		func() error { return c.AddTodoAssignee(context.Background(), "task-1", "ou_owner", "") },
		func() error { return c.RemoveTodoAssignee(context.Background(), "task-1", "") },
	} {
		if err := run(); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
}

func TestTodoTaskDoesNotRetryUnknownHTTPOutcome(t *testing.T) {
	calls := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusGatewayTimeout)
	})
	_, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "待办", DueUnixMillis: 1, ClientToken: "intent", Extra: "id", AssigneeOpenID: "ou_owner", SourceURL: "https://example.com/message"})
	if err == nil || calls != 1 {
		t.Fatalf("unknown outcome must return to durable caller: calls=%d err=%v", calls, err)
	}
}

func TestTodoTaskFieldsUsesExplicitTimedDeadline(t *testing.T) {
	payload, err := todoTaskFields(TodoTaskInput{Summary: "补齐验收记录", DueUnixMillis: 1792555200000, DueHasTime: true})
	if err != nil || payload.Due == nil || payload.Due.IsAllDay == nil || *payload.Due.IsAllDay || payload.Due.Timestamp == nil || *payload.Due.Timestamp != "1792555200000" {
		t.Fatalf("timed payload=%+v err=%v", payload, err)
	}
}

func TestTodoTaskScopeDenialIsStructuredWithoutGuessingTransportErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusOK} {
		c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"code":99991672,"msg":"Access denied"}`))
		})
		_, err := c.GetTodoTask(context.Background(), "task-1")
		var denied *TodoTaskAPIError
		if !errors.As(err, &denied) || denied.Code != 99991672 || !IsTodoTaskScopeDenied(err) {
			t.Fatalf("scope denial lost: %v", err)
		}
	}
	if IsTodoTaskScopeDenied(errors.New("code=99991672 connection reset")) {
		t.Fatal("guessed definitive denial from error text")
	}
}

func TestTodoTaskStructuredPermanentErrors(t *testing.T) {
	missing := &TodoTaskAPIError{Code: 1470404}
	denied := &TodoTaskAPIError{Code: 99991672}
	if !IsTodoTaskNotFound(missing) || IsTodoTaskNotFound(denied) || !IsTodoTaskScopeDenied(denied) || IsTodoTaskNotFound(errors.New("code=1470404 timeout")) {
		t.Fatal("permanent Task API errors must rely on structured codes")
	}
}

func TestCompleteTodoTaskUsesDedicatedCompletionPatch(t *testing.T) {
	requests := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != http.MethodPatch || r.URL.Path != "/open-apis/task/v2/tasks/task-1" || r.URL.Query().Get("user_id_type") != "open_id" {
			t.Errorf("wrong completion endpoint: %s %s", r.Method, r.URL)
		}
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body) != 2 {
			t.Fatalf("completion changed envelope: %v", body)
		}
		var fields []string
		_ = json.Unmarshal(body["update_fields"], &fields)
		var task map[string]string
		if err := json.Unmarshal(body["task"], &task); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(fields, []string{"completed_at"}) || len(task) != 1 || task["completed_at"] != "1792581000000" {
			t.Fatalf("unsafe completion payload: %v %v", fields, task)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
	})
	if err := c.CompleteTodoTask(context.Background(), "task-1", 1792581000000); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("completion sent %d times", requests)
	}
	for _, at := range []int64{0, -1} {
		if err := c.CompleteTodoTask(context.Background(), "task-1", at); err == nil {
			t.Fatal("completion API allowed reopening/invalid timestamp")
		}
	}
	if requests != 1 {
		t.Fatal("invalid completion reached remote")
	}
}

func TestCompleteTodoTaskScopeDenialIsNotCompletion(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":99991672,"msg":"scope denied"}`))
	})
	if err := c.CompleteTodoTask(context.Background(), "task-1", 1792581000000); !IsTodoTaskScopeDenied(err) {
		t.Fatalf("denial not preserved: %v", err)
	}
}
