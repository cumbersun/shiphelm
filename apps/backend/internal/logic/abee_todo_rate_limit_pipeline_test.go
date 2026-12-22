package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTodoRateLimitPersistsThenRetriesAfterRestart(t *testing.T) {
	for _, mode := range []string{"429"} {
		t.Run(mode, func(t *testing.T) {
			db := tasklistPipelineDB(t)
			ctx := context.Background()
			store := repo.NewAbeeTodoRepository(db)
			list, guid := uuid.NewString(), uuid.NewString()
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_recovery", "我明天整理")
			m.MessagePosition = "12"
			evidence, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
			if e != nil {
				t.Fatal(e)
			}
			now := time.Now().UTC()
			item := repo.AbeeTodoItem{Environment: "test", AppID: "pipeline-app", ChatID: "oc_group", SourceMessageID: m.MessageID, SourceItemKey: "one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3, RunKind: "daily", Summary: "整理记录", AssigneeOpenID: "ou_owner", DueDate: "2026-10-21", RecognizedAt: now.Add(-2 * time.Hour), CreateAfter: now.Add(-time.Hour)}
			if ok, e := store.Enqueue(ctx, item); e != nil || !ok {
				t.Fatal(ok, e)
			}
			var id string
			db.Raw(`SELECT id::text FROM lark_abee_group_todos WHERE app_id=?`, item.AppID).Scan(&id)
			if e = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',attempt_count=1,revision=1,locked_until=now()+interval '2 minutes' WHERE id=?::uuid`, id).Error; e != nil {
				t.Fatal(e)
			}
			item, _, e = store.Load(ctx, id, item.Environment, item.AppID)
			if e != nil {
				t.Fatal(e)
			}
			token := item.CreateToken
			var mu sync.Mutex
			posts := 0
			var remote *larktask.Task
			deleted := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case strings.Contains(r.URL.Path, "tenant_access_token"):
					fmt.Fprint(w, `{"code":0,"tenant_access_token":"local-test-token","expire":7200}`)
				case r.Method == http.MethodPost && r.URL.Path == "/open-apis/task/v2/tasks":
					posts++
					var body larktask.InputTask
					if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
						t.Error(e)
					}
					if body.ClientToken == nil || *body.ClientToken != token || len(body.Tasklists) != 1 || *body.Tasklists[0].TasklistGuid != list {
						t.Error("original frozen intent/index changed")
					}
					remote = &larktask.Task{Guid: &guid, Extra: body.Extra, Origin: body.Origin, CompletedAt: ptrTodoString("0"), Status: ptrTodoString("todo")}
					code := 500
					if mode == "429" {
						code = 429
						w.Header().Set("Retry-After", "1")
					}
					if mode == "503" {
						code = 503
					}
					if posts > 1 {
						json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"task": remote}})
						return
					}
					remote = nil
					w.WriteHeader(code)
					fmt.Fprint(w, `{"code":99991400,"msg":"injected ambiguous server error"}`)
				case strings.Contains(r.URL.Path, "/tasklists/"):
					if !strings.Contains(r.URL.Path, list) {
						t.Error("read wrong tasklist")
					}
					fmt.Fprint(w, `{"code":0,"data":{"items":[],"has_more":false}}`)
				case r.Method == http.MethodDelete:
					deleted = true
					fmt.Fprint(w, `{"code":0}`)
				case r.Method == http.MethodGet:
					if deleted {
						w.WriteHeader(404)
						fmt.Fprint(w, `{"code":1470404}`)
						return
					}
					if remote == nil {
						t.Error("GET before create")
					}
					json.NewEncoder(w).Encode(map[string]any{"code": 0, "data": map[string]any{"task": remote}})
				default:
					t.Error("unexpected HTTP method/path")
				}
			}))
			defer srv.Close()
			client := func() *larkopenapi.Client {
				return larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: srv.URL, AppID: item.AppID, AppSecret: "local-test-secret", TimeoutSeconds: 3})
			}
			preflight := func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil }
			if mode == "restart-before-persist" {
				input, e := PrepareAbeeTodoTaskInput(item, evidence, "applink.larksuite.com")
				if e != nil {
					t.Fatal(e)
				}
				input.RecoveryTasklistGUID = list
				if _, ok, e := store.PromotePrecheckedClaim(ctx, item, 120, input.SourceURL, list); e != nil || !ok {
					t.Fatal(ok, e)
				}
				if _, e := client().CreateTodoTask(ctx, input); e == nil {
					t.Fatal("fixture did not lose response")
				}
				if e = db.Exec(`UPDATE lark_abee_group_todos SET locked_until=now()-interval '1 second' WHERE id=?::uuid`, id).Error; e != nil {
					t.Fatal(e)
				}
			} else {
				if _, e := RunAbeeTodoClaimedCreate(ctx, store, client(), item, preflight, "applink.larksuite.com", 120, list); e == nil {
					t.Fatal("lost response not reported")
				}
			}
			if mode == "recall-before-recovery" {
				if _, e := store.CancelSource(ctx, item.Environment, item.AppID, item.ChatID, item.SourceMessageID); e != nil {
					t.Fatal(e)
				}
			}

			fresh := repo.NewAbeeTodoRepository(db)
			got, _, e := fresh.Load(ctx, id, item.Environment, item.AppID)
			if e != nil || got.Status != "PENDING" || got.CreateAfter.Before(now.Add(59*time.Second)) || got.CreateToken != token {
				t.Fatalf("rate-limit not durably deferred: status=%s err=%v", got.Status, e)
			}
			stale := item
			stale.Status = "CREATING"
			stale.Revision++
			if ok, e := fresh.DeferRateLimitedCreate(ctx, stale, 60); e != nil || ok {
				t.Fatal("stale claim accepted", ok, e)
			}
			// Simulate the clock reaching the persisted due time in disposable PG.
			if e = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',attempt_count=attempt_count+1,revision=revision+1,create_after=now()-interval '1 second',locked_until=now()+interval '2 minutes' WHERE id=?::uuid`, id).Error; e != nil {
				t.Fatal(e)
			}
			got, _, _ = fresh.Load(ctx, id, item.Environment, item.AppID)
			if _, e = RunAbeeTodoClaimedCreate(ctx, fresh, client(), got, preflight, "applink.larksuite.com", 120, list); e != nil {
				t.Fatal(e)
			}
			got, _, _ = fresh.Load(ctx, id, item.Environment, item.AppID)
			if got.Status != "CREATED" || got.TaskGUID != guid || got.CreateToken != token || posts != 2 {
				t.Fatal("retry did not create exactly once", got.Status, posts)
			}
		})
	}
}
