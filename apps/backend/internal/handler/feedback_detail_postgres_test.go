package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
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

func TestFeedbackDetailPostgresHTTPResultsAndConsistentSnapshot(t *testing.T) {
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
	if _, err := db.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS username TEXT NOT NULL DEFAULT '测试用户', ADD COLUMN IF NOT EXISTS avatar_url TEXT, ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id, qcID, processingID, participantID, objectID, attachmentID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "详情结果快照", CreatedBy: actor, UpdatedBy: actor}
		if err := r.Create(context.Background(), row); err != nil {
			return err
		}
		for i := 1; i <= 105; i++ {
			key, module := uuid.NewString(), "issueProcessing"
			if i == 1 {
				key, module = qcID, "issueEvaluation"
			}
			if i == 2 {
				key = processingID
			}
			data := `{"data":{"rootCause":"旧处理结果"},"attachmentIds":[]}`
			if i == 1 {
				data = `{"data":{"comment":"QC结果"},"attachmentIds":[]}`
			}
			if err := r.CreateSubmission(context.Background(), &repo.FeedbackSubmissionRecord{ID: key, FeedbackID: id, ModuleKey: module, Action: "submit_processing", SubmittedBy: actor, SubmittedVersion: int64(i), CycleNo: 1, NodeAttempt: i, Snapshot: repo.JSONBytes(data), OperationID: uuid.NewString()}); err != nil {
				return err
			}
		}
		row.Stage, row.CurrentStep, row.NodeAttempt = "processing", "issue_processing", 106
		row.NodeData = repo.JSONBytes(`{"issueProcessing":{"rootCause":"重新编辑"},"issueEvaluation":{"comment":"旧QC草稿"}}`)
		pointers, _ := json.Marshal(map[string]types.FeedbackResultValidity{"issueEvaluation": {SubmissionID: qcID, SubmittedVersion: 1, CycleNo: 1, NodeAttempt: 1, Valid: true}, "issueProcessing": {SubmissionID: processingID, SubmittedVersion: 2, CycleNo: 1, NodeAttempt: 2, Valid: false}})
		row.NodeResultValidity = repo.JSONBytes(pointers)
		if err := r.Save(context.Background(), row, 1); err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by) VALUES(?,?,'TS',?,?)`, participantID, id, actor, actor).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO storage_objects(id,status,content_type,size_bytes) VALUES(?,'ACTIVE','text/plain',42)`, objectID).Error; err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO attachments(id,entity_type,entity_id,file_url,file_name,storage_object_id,module_key,created_by) VALUES(?,'feedback',?,'https://private-storage.example/file','file.txt',?,'description',?)`, attachmentID, id, objectID, actor).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	var changed atomic.Bool
	hook := "feedback-detail-" + uuid.NewString()
	if err := gdb.Callback().Query().After("gorm:query").Register(hook, func(query *gorm.DB) {
		if query.Statement.Table != "feedback_tickets" || !changed.CompareAndSwap(false, true) {
			return
		}
		write, err := db.Begin()
		if err != nil {
			t.Error(err)
			return
		}
		defer write.Rollback()
		if _, err = write.Exec(`UPDATE feedback_participants SET deleted_at=now() WHERE id=$1`, participantID); err != nil {
			t.Error(err)
			return
		}
		if _, err = write.Exec(`UPDATE feedback_tickets SET version=version+1 WHERE id=$1`, id); err != nil {
			t.Error(err)
			return
		}
		if err = write.Commit(); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer gdb.Callback().Query().Remove(hook)
	request := func() (*httptest.ResponseRecorder, types.FeedbackIssueDetail) {
		r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/"+id, nil)
		r = pathvar.WithVars(r, map[string]string{"id": id})
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
		w := httptest.NewRecorder()
		GetFeedbackDetailHandler(&svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb)})(w, r.WithContext(ctx))
		var body struct {
			Data types.FeedbackIssueDetail `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return w, body.Data
	}
	w, first := request()
	if w.Code != 200 || !changed.Load() || first.Version != 2 || len(first.Participants) != 1 || first.Participants[0].Name == "" {
		t.Fatal("inconsistent snapshot", w.Code, w.Body.String())
	}
	// Legacy issue_processing nodes now expose the QC assessment module.
	if first.NodeData.IssueEvaluation == nil || first.NodeData.IssueEvaluation.Comment == nil || *first.NodeData.IssueEvaluation.Comment != "旧QC草稿" || first.NodeData.IssueProcessing != nil || first.NodeResults.IssueEvaluation == nil || first.NodeResults.IssueEvaluation.SubmissionID != qcID || first.NodeResults.IssueProcessing.SubmissionID != processingID || !first.NodeResultValidity["issueEvaluation"].Valid || first.NodeResultValidity["issueProcessing"].Valid {
		t.Fatal("lost result pointers", w.Body.String())
	}
	if len(first.Attachments) != 1 || first.Attachments[0].SizeBytes == nil || *first.Attachments[0].SizeBytes != 42 {
		t.Fatal("lost attachment metadata", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "private-storage.example") {
		t.Fatal("permanent attachment URL leaked")
	}
	if first.FieldRules["issueEvaluation.comment"].ReadOnly != true || first.FieldRules["issueProcessing.rootCause"].ReadOnly != true {
		t.Fatal("unavailable editing advertised")
	}
	w, next := request()
	if w.Code != 200 || next.Version != 3 || len(next.Participants) != 0 {
		t.Fatal("new snapshot not observed", w.Body.String())
	}
}
