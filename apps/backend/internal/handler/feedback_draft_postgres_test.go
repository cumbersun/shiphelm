package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackDraftPostgresHTTPIsolationReplayAndSuspension(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id := uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "suggestion", Title: "草稿 " + id, CreatedBy: actor, UpdatedBy: actor}
		if err := repo.NewFeedbackRepository(tx).Create(context.Background(), row); err != nil {
			return err
		}
		return tx.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: "PD", UserID: actor, CreatedBy: actor}).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`UPDATE feedback_tickets SET stage='processing', current_step='suggestion_evaluation', node_data='{"suggestionEvaluation":{"priority":"P1","complexity":"L3","suggestionType":"交互优化"}}' WHERE id=?`, id).Error; err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	call := func(body, key, user, authorizedSpace string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPatch, "/api/feedbacks/"+id, strings.NewReader(body))
		r = pathvar.WithVars(r, map[string]string{"id": id})
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{authorizedSpace}})
		w := httptest.NewRecorder()
		SaveFeedbackDraftHandler(service)(w, r.WithContext(ctx))
		return w
	}
	body := `{"expectedVersion":1,"nodeData":{"suggestionEvaluation":{"conclusion":"无法判断","reply":"请补充信息"}}}`
	key := uuid.NewString()
	w := call(body, key, actor, space)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			OperationID string
			Detail      struct {
				Stage, CurrentStep string
				Version            int64
				FieldRules         map[string]struct{ Visible, ReadOnly, Required bool }
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.Detail.Version != 2 || response.Data.Detail.CurrentStep != "suggestion_evaluation" || response.Data.Detail.FieldRules["suggestionEvaluation.priority"].Visible || !response.Data.Detail.FieldRules["suggestionEvaluation.reply"].Required {
		t.Fatal(w.Body.String(), err)
	}
	replay := call(body, key, actor, space)
	if replay.Code != 200 || !strings.Contains(replay.Body.String(), response.Data.OperationID) {
		t.Fatal("replay", replay.Code, replay.Body.String())
	}
	for _, tc := range []struct {
		body, user, scope string
		status            int
	}{
		{body, actor, space, 409},
		{`{"expectedVersion":2,"nodeData":{"issueProcessing":{"rootCause":"wrong type"}}}`, actor, space, 400},
		{`{"expectedVersion":2,"nodeData":{"suggestionEvaluation":{"reply":"no role"}}}`, "00000000-0000-0000-0000-000000000099", space, 403},
		{`{"expectedVersion":2,"title":"cross space"}`, actor, "00000000-0000-0000-0000-000000000098", 403},
	} {
		got := call(tc.body, uuid.NewString(), tc.user, tc.scope)
		if got.Code != tc.status {
			t.Fatal(tc, got.Code, got.Body.String())
		}
	}
	row, err := service.FeedbackRepo.FindOne(context.Background(), id)
	if err != nil || row.Version != 2 || strings.Contains(string(row.NodeData), `"priority"`) || strings.Contains(string(row.NodeData), `"suggestionType"`) || strings.Contains(string(row.NodeData), `"complexity"`) {
		t.Fatal(row, err)
	}
	history, err := service.FeedbackRepo.Submissions(context.Background(), id, 0, "", 20)
	if err != nil || len(history) != 0 {
		t.Fatal("draft created formal history", history, err)
	}
	if err := gdb.Exec("UPDATE feedback_tickets SET is_suspended=true, suspend_reason='等待补充' WHERE id=?", id).Error; err != nil {
		t.Fatal(err)
	}
	got := call(`{"expectedVersion":2,"nodeData":{"suggestionEvaluation":{"reply":"挂起中提交草稿"}}}`, uuid.NewString(), actor, space)
	if got.Code != 409 {
		t.Fatal(got.Code, got.Body.String())
	}
	got = call(fmt.Sprintf(`{"expectedVersion":2,"title":%q}`, "挂起后补充描述"), uuid.NewString(), actor, space)
	if got.Code != http.StatusForbidden {
		t.Fatal("suspended basic fields changed", got.Code, got.Body.String())
	}
	row, err = service.FeedbackRepo.FindOne(context.Background(), id)
	if err != nil || row.Version != 2 || !row.IsSuspended || row.Stage != "processing" {
		t.Fatal(row, err)
	}
}

func TestFeedbackDraftPostgresHTTPHiddenSuggestionRestoration(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	for _, conclusion := range []string{"无效建议", "无法判断"} {
		t.Run(conclusion, func(t *testing.T) {
			id := uuid.NewString()
			if err := gdb.Transaction(func(tx *gorm.DB) error {
				row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "suggestion", Title: "字段恢复 " + id, CreatedBy: actor, UpdatedBy: actor}
				if err := repo.NewFeedbackRepository(tx).Create(context.Background(), row); err != nil {
					return err
				}
				return tx.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: "PD", UserID: actor, CreatedBy: actor}).Error
			}); err != nil {
				t.Fatal(err)
			}
			if err := gdb.Exec(`UPDATE feedback_tickets SET stage='processing', current_step='suggestion_evaluation' WHERE id=?`, id).Error; err != nil {
				t.Fatal(err)
			}
			call := func(method, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "/api/feedbacks/"+id, strings.NewReader(body))
				r = pathvar.WithVars(r, map[string]string{"id": id})
				r.Header.Set("Idempotency-Key", uuid.NewString())
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
				w := httptest.NewRecorder()
				if method == http.MethodGet {
					GetFeedbackDetailHandler(service)(w, r.WithContext(ctx))
				} else {
					SaveFeedbackDraftHandler(service)(w, r.WithContext(ctx))
				}
				if w.Code != http.StatusOK {
					t.Fatal(w.Code, w.Body.String())
				}
				return w
			}
			body := fmt.Sprintf(`{"expectedVersion":1,"nodeData":{"suggestionEvaluation":{"conclusion":%q,"reply":"回复","suggestionType":"交互优化","priority":"P2","complexity":"L3"}}}`, conclusion)
			call(http.MethodPatch, body)
			assertDetail := func(expectedConclusion string, expectedVersion int64, visible bool) {
				w := call(http.MethodGet, "")
				var result struct {
					Data struct {
						Version            int64
						Stage, CurrentStep string
						NodeData           map[string]map[string]any
						FieldRules         map[string]struct{ Visible, ReadOnly, Required bool }
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
					t.Fatal(err)
				}
				values := result.Data.NodeData["suggestionEvaluation"]
				if result.Data.Version != expectedVersion || result.Data.Stage != "processing" || result.Data.CurrentStep != "suggestion_evaluation" || values["conclusion"] != expectedConclusion || values["priority"] != nil || values["complexity"] != nil || values["suggestionType"] != nil || values["reply"] != "回复" {
					t.Fatal("hidden assessment fields were restored after conclusion changed", w.Body.String())
				}
				for _, field := range []string{"suggestionType", "priority", "complexity"} {
					rule := result.Data.FieldRules["suggestionEvaluation."+field]
					if rule.Visible != visible || rule.Required != visible || rule.ReadOnly == visible {
						t.Fatal("assessment visibility or validation mismatch", field, rule)
					}
				}
			}
			assertDetail(conclusion, 2, false)
			call(http.MethodPatch, `{"expectedVersion":2,"nodeData":{"suggestionEvaluation":{"conclusion":"有效建议"}}}`)
			assertDetail("有效建议", 3, true)
			history, err := service.FeedbackRepo.Submissions(context.Background(), id, 0, "", 20)
			if err != nil || len(history) != 0 {
				t.Fatal("saving hidden values created formal history", history, err)
			}
		})
	}
}
