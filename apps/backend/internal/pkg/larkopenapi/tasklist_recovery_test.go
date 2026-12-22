package larkopenapi

import (
	"context"
	"encoding/json"
	"fmt"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"net/http"
	"strings"
	"testing"
)

const recoveryListTestGUID = "d300a75f-c56a-4be9-80d1-e47653028ceb"

func TestCreateTodoTaskAtomicallyIncludesRecoveryTasklist(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var got larktask.InputTask
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		if len(got.Tasklists) != 1 || got.Tasklists[0].TasklistGuid == nil || *got.Tasklists[0].TasklistGuid != recoveryListTestGUID {
			t.Error("create omitted pinned tasklist")
		}
		fmt.Fprint(w, `{"code":0,"data":{"task":{"guid":"one"}}}`)
	})
	_, err := c.CreateTodoTask(context.Background(), TodoTaskInput{Summary: "one", AssigneeOpenID: "ou_owner", DueUnixMillis: 1792454400000, SourceURL: "https://example.com/one", ClientToken: "same-token", Extra: "local-id", RecoveryTasklistGUID: recoveryListTestGUID})
	if err != nil {
		t.Fatal(err)
	}
}
func TestTodoTasklistRecoveryRequiresCompletePagesAndDetails(t *testing.T) {
	for _, mode := range []string{"complete", "second-page-error", "loop", "missing-has-more", "detail-error", "over-limit"} {
		t.Run(mode, func(t *testing.T) {
			posts, details := 0, 0
			c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					posts++
					t.Error("recovery attempted a write")
				}
				if strings.Contains(r.URL.Path, "/tasklists/") {
					page := r.URL.Query().Get("page_token")
					if page == "" {
						fmt.Fprint(w, `{"code":0,"data":{"items":[{"guid":"one"}],"has_more":true,"page_token":"next"}}`)
						return
					}
					switch mode {
					case "second-page-error":
						w.WriteHeader(429)
						return
					case "loop":
						fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":true,"page_token":"next"}}`)
						return
					case "missing-has-more":
						fmt.Fprint(w, `{"code":0,"data":{"items":[]}}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":{"items":[{"guid":"two"}],"has_more":false}}`)
					return
				}
				details++
				if mode == "detail-error" {
					w.WriteHeader(403)
					return
				}
				guid := "one"
				if strings.HasSuffix(r.URL.Path, "two") {
					guid = "two"
				}
				fmt.Fprintf(w, `{"code":0,"data":{"task":{"guid":%q,"extra":"local-id","origin":{"href":{"url":"https://example.com/one"}}}}}`, guid)
			})
			limit := 10
			if mode == "over-limit" {
				limit = 1
			}
			tasks, err := c.ListTodoTasklistTasks(context.Background(), recoveryListTestGUID, limit)
			if mode == "complete" {
				if err != nil || len(tasks) != 2 || details != 2 {
					t.Fatalf("tasks=%d details=%d err=%v", len(tasks), details, err)
				}
			} else if err == nil || tasks != nil {
				t.Fatal("partial result accepted")
			}
			if posts != 0 {
				t.Fatal("recovery wrote task")
			}
		})
	}
}
