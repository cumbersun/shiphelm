package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func tasklistPipelineDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("ABEE_TODO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("disposable localhost PostgreSQL not configured")
	}
	u, e := url.Parse(dsn)
	if e != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" && u.Hostname() != "::1") {
		t.Fatal("requires disposable localhost PG")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, e := gorm.Open(postgres.Open(dsn), cfg)
	if e != nil {
		t.Fatal(e)
	}
	schema := "abee_tasklist_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if e = admin.Exec("CREATE SCHEMA " + schema).Error; e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		if e := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; e != nil {
			t.Error(e)
		}
		s, _ := admin.DB()
		s.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, e := gorm.Open(postgres.Open(u.String()), cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s, _ := db.DB(); s.Close() })
	for _, n := range []string{"group_todos", "group_todo_owners", "group_todo_runs", "group_todo_run_links", "todo_extraction_checkpoints", "group_todo_precheck_block", "group_todo_prechecking", "group_todo_deleting", "group_todo_source_url", "group_todo_due_at", "group_todo_object_reference", "group_todo_fulfilled", "group_todo_recovery_tasklist"} {
		b, e := os.ReadFile("../../sql/migrations/add_lark_abee_" + n + ".sql")
		if e != nil {
			t.Fatal(e)
		}
		if e = db.Exec(string(b)).Error; e != nil {
			t.Fatal(n, e)
		}
	}
	return db
}
func TestAbeeTodoTasklistPostgresHTTPPipelineLostResponseRestartAndRecall(t *testing.T) {
	for _, mode := range []string{"response-lost", "restart-before-persist", "recall-before-recovery"} {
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
			if e = db.Exec(`UPDATE lark_abee_group_todos SET status='PRECHECKING',revision=1,locked_until=now()+interval '2 minutes' WHERE id=?::uuid`, id).Error; e != nil {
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
					conn, _, e := w.(http.Hijacker).Hijack()
					if e != nil {
						t.Error(e)
						return
					}
					conn.Close()
				case strings.Contains(r.URL.Path, "/tasklists/"):
					if !strings.Contains(r.URL.Path, list) {
						t.Error("read wrong tasklist")
					}
					fmt.Fprintf(w, `{"code":0,"data":{"items":[{"guid":%q}],"has_more":false}}`, guid)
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
			// A new repository and new HTTP client model a fresh process. The tick itself
			// marks an expired CREATING claim unknown and invokes positive recovery.
			fresh := repo.NewAbeeTodoRepository(db)
			in := AbeeTodoTaskTickInput{Environment: item.Environment, AppID: item.AppID, CleanupEnabled: true, LeaseSeconds: 120, RecoveryTasklistGUID: uuid.NewString()}
			if _, e := RunAbeeTodoTaskTick(ctx, fresh, client(), nil, in); e != nil {
				t.Fatal(e)
			}
			got, _, e := fresh.Load(ctx, id, item.Environment, item.AppID)
			if e != nil || got.TaskGUID != guid || got.CreateToken != token || got.RecoveryTasklistGUID != list {
				t.Fatal("failed to find original", got, e)
			}
			want := "CREATED"
			if mode == "recall-before-recovery" {
				want = "CANCEL_PENDING"
			}
			if got.Status != want {
				t.Fatal(got.Status, want)
			}
			if _, e := RunAbeeTodoTaskTick(ctx, fresh, client(), nil, in); e != nil {
				t.Fatal(e)
			}
			got, _, _ = fresh.Load(ctx, id, item.Environment, item.AppID)
			if mode == "recall-before-recovery" && got.Status != "CANCELLED" {
				t.Fatal("recovered orphan was not cleaned", got.Status)
			}
			mu.Lock()
			count := posts
			mu.Unlock()
			if count != 1 {
				t.Fatalf("create POST count=%d, want original only", count)
			}
		})
	}
}
