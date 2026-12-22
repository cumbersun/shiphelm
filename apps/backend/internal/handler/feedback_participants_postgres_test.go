package handler

import (
	"context"
	"database/sql"
	"encoding/json"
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

func TestFeedbackParticipantsPostgresHTTPReplaceReplayAndAuthority(t *testing.T) {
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
	other, id := uuid.NewString(), uuid.NewString()
	if err := gdb.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS status TEXT DEFAULT 'active'`).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`UPDATE users SET status='active' WHERE id=?`, actor).Error; err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`INSERT INTO users(id,username,status) VALUES(?, '参与人', 'active')`, other).Error; err != nil {
		t.Fatal(err)
	}
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := repo.NewFeedbackRepository(tx).Create(context.Background(), &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "人员维护", CreatedBy: actor, UpdatedBy: actor}); err != nil {
			return err
		}
		return tx.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: "QC", UserID: other, CreatedBy: actor}).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	call := func(body, key, user, scope string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PATCH", "/api/feedbacks/"+id, strings.NewReader(body))
		r = pathvar.WithVars(r, map[string]string{"id": id})
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		SaveFeedbackDraftHandler(service)(w, r.WithContext(ctx))
		return w
	}
	body := `{"expectedVersion":1,"participants":[{"roleCode":"TS","userId":"` + actor + `"},{"roleCode":"QC","userId":"` + other + `"}]}`
	key := uuid.NewString()
	w := call(body, key, actor, space)
	if w.Code != 200 {
		t.Fatal("participant replacement", w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			Detail struct {
				Version      int64
				Participants []struct{ RoleCode, UserID string }
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.Detail.Version != 2 || len(response.Data.Detail.Participants) != 2 {
		t.Fatal(w.Body.String(), err)
	}
	if w := call(body, key, actor, space); w.Code != 200 {
		t.Fatal("replay", w.Code, w.Body.String())
	}
	if w := call(`{"expectedVersion":2,"participants":[{"roleCode":"TSCheck","userId":"`+other+`"}]}`, uuid.NewString(), other, space); w.Code != 403 {
		t.Fatal("QC cannot grant itself reviewer role", w.Code, w.Body.String())
	}
	if w := call(body, key, actor, uuid.NewString()); w.Code != 403 {
		t.Fatal("replay still checks space", w.Code, w.Body.String())
	}
	for _, invalid := range []string{`{"roleCode":"DEV","userId":"` + other + `"}`, `{"roleCode":"TS","userId":"not-a-uuid"}`, `{"roleCode":"QC","userId":"` + uuid.NewString() + `"}`} {
		if w := call(`{"expectedVersion":2,"participants":[`+invalid+`]}`, uuid.NewString(), actor, space); w.Code != 400 {
			t.Fatal("invalid participant", w.Code, w.Body.String())
		}
	}
	if err := gdb.Exec(`UPDATE feedback_tickets SET stage='pending_confirmation',current_step='ts_confirmation',is_suspended=true WHERE id=?`, id).Error; err != nil {
		t.Fatal(err)
	}
	if w := call(`{"expectedVersion":2,"participants":[]}`, uuid.NewString(), actor, space); w.Code != 403 {
		t.Fatal("suspended feedback must reject participant edits", w.Code, w.Body.String())
	}
	var active, deleted, formal int64
	gdb.Model(&repo.FeedbackParticipantRecord{}).Where("feedback_id=? AND deleted_at IS NULL", id).Count(&active)
	gdb.Model(&repo.FeedbackParticipantRecord{}).Where("feedback_id=? AND deleted_at IS NOT NULL", id).Count(&deleted)
	gdb.Model(&repo.FeedbackSubmissionRecord{}).Where("feedback_id=?", id).Count(&formal)
	if active != 2 || deleted != 0 || formal != 0 {
		t.Fatal("denied participant edit changed state/history", active, deleted, formal)
	}
}
