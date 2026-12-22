package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackHistoryPostgresHTTPPaginationAndValidity(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name string
	if err := db.QueryRow("SELECT current_database()").Scan(&name); err != nil || name != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id, foreignID, qcID, oldProcessingID, newProcessingID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "历史分页", CreatedBy: actor, UpdatedBy: actor}
		if err := r.Create(context.Background(), row); err != nil {
			return err
		}
		if err := r.Create(context.Background(), &repo.FeedbackTicketRecord{ID: foreignID, SpaceID: space, FeedbackType: "issue", Title: "其他反馈", CreatedBy: actor, UpdatedBy: actor}); err != nil {
			return err
		}
		for i, item := range []struct{ id, feedback, module string }{{qcID, id, "issueEvaluation"}, {oldProcessingID, id, "issueProcessing"}, {newProcessingID, id, "issueProcessing"}, {uuid.NewString(), foreignID, "issueProcessing"}} {
			if err := r.CreateSubmission(context.Background(), &repo.FeedbackSubmissionRecord{ID: item.id, FeedbackID: item.feedback, ModuleKey: item.module, Action: "submit_processing", SubmittedBy: actor, SubmittedVersion: int64(i + 1), CycleNo: 1, NodeAttempt: i + 1, Snapshot: repo.JSONBytes(`{"data":{"comment":"正式结果"},"attachmentIds":[]}`), OperationID: uuid.NewString()}); err != nil {
				return err
			}
		}
		validity, _ := json.Marshal(map[string]any{"issueEvaluation": map[string]any{"submissionId": qcID, "valid": true}, "issueProcessing": map[string]any{"submissionId": newProcessingID, "valid": false}})
		row.NodeResultValidity = repo.JSONBytes(validity)
		return r.Save(context.Background(), row, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{FeedbackRepo: repo.NewFeedbackRepository(gdb)}
	request := func(feedbackID, cursor, scope string) (*httptest.ResponseRecorder, types.FeedbackHistoryResponse) {
		r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/"+feedbackID+"/history?pageSize=2&cursor="+cursor, nil)
		r = pathvar.WithVars(r, map[string]string{"id": feedbackID})
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		w := httptest.NewRecorder()
		GetFeedbackHistoryHandler(service)(w, r.WithContext(ctx))
		var body struct {
			Data types.FeedbackHistoryResponse `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return w, body.Data
	}
	w, first := request(id, "", space)
	if w.Code != 200 || len(first.Items) != 2 || first.Items[0].ID != newProcessingID || first.Items[1].ID != oldProcessingID || first.Items[0].Valid || first.Items[1].Valid || first.NextCursor == "" {
		t.Fatal(w.Code, w.Body.String())
	}
	w, second := request(id, first.NextCursor, space)
	if w.Code != 200 || len(second.Items) != 1 || second.Items[0].ID != qcID || !second.Items[0].Valid || second.NextCursor != "" {
		t.Fatal(w.Code, w.Body.String())
	}
	w, _ = request(foreignID, first.NextCursor, space)
	if w.Code != 400 {
		t.Fatal("cursor crossed feedback", w.Code)
	}
	w, _ = request(id, "", uuid.NewString())
	if w.Code != 403 {
		t.Fatal("scope bypass", w.Code)
	}
}
