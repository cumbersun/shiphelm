package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackAttachmentPostgresHTTPBindDeleteReplayAndHistory(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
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
	id, object := uuid.NewString(), uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := repo.NewFeedbackRepository(tx).Create(context.Background(), &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "附件写入", CreatedBy: actor, UpdatedBy: actor}); err != nil {
			return err
		}
		return tx.Exec(`INSERT INTO storage_objects(id,provider,bucket,object_key,status,created_by,size_bytes,content_type,extra) VALUES(?,'s3','feedback-tests',?,'DRAFT',?,42,'text/plain','{"standalone":true,"category":"requirement-attachment"}')`, object, "feedback/"+object+".txt", actor).Error
	})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb), StorageClient: &feedbackAttachmentHTTPStorage{}, ModelStores: svc.ModelStores{AttachmentsModel: model.NewAttachmentsModel(sqlx.NewSqlConnFromDB(db))}}
	call := func(method, file, body, key, scope string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/attachments"+func() string {
			if file != "" {
				return "/" + file
			}
			return ""
		}(), strings.NewReader(body))
		r = pathvar.WithVars(r, map[string]string{"id": file})
		r.Header.Set("Idempotency-Key", key)
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		if method == http.MethodPost {
			CreateAttachmentHandler(service)(w, r.WithContext(ctx))
		} else {
			DeleteAttachmentHandler(service)(w, r.WithContext(ctx))
		}
		return w
	}
	body := `{"entityType":"feedback","entityId":"` + id + `","moduleKey":"description","storageObjectId":"` + object + `","fileName":"原名.txt","expectedVersion":1}`
	key := uuid.NewString()
	if w := call(http.MethodPost, "", body, key, uuid.NewString()); w.Code != 403 {
		t.Fatal("space scope", w.Code, w.Body.String())
	}
	for _, invalidBody := range []string{
		strings.Replace(body, `"moduleKey":"description"`, `"moduleKey":"suggestionEvaluation"`, 1),
		strings.Replace(body, `"fileName":"原名.txt"`, `"fileName":"payload.exe"`, 1),
		strings.Replace(body, `"fileName":"原名.txt"`, `"fileName":"../原名.txt"`, 1),
	} {
		if w := call(http.MethodPost, "", invalidBody, uuid.NewString(), space); w.Code != 400 {
			t.Fatal("invalid binding", w.Code, w.Body.String())
		}
	}
	for _, tc := range []struct {
		update string
		status int
	}{
		{`size_bytes=20971521`, 400},
		{`size_bytes=NULL`, 400},
		{`deleted_at=now()`, 403},
		{`extra='{}'`, 403},
	} {
		if _, err := db.Exec(`UPDATE storage_objects SET `+tc.update+` WHERE id=$1`, object); err != nil {
			t.Fatal(err)
		}
		if w := call(http.MethodPost, "", body, uuid.NewString(), space); w.Code != tc.status {
			t.Fatal("invalid object", w.Code, w.Body.String())
		}
		if _, err := db.Exec(`UPDATE storage_objects SET size_bytes=42,deleted_at=NULL,extra='{"standalone":true,"category":"requirement-attachment"}' WHERE id=$1`, object); err != nil {
			t.Fatal(err)
		}
	}
	var unchangedVersion int64
	if err := db.QueryRow(`SELECT version FROM feedback_tickets WHERE id=$1`, id).Scan(&unchangedVersion); err != nil || unchangedVersion != 1 {
		t.Fatal("failed binding changed version", unchangedVersion, err)
	}
	w := call(http.MethodPost, "", body, key, space)
	if w.Code != 201 {
		t.Fatal("bind endpoint", w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			OperationID string
			Attachment  struct{ ID, FileName string }
			Detail      struct {
				ID      string
				Version int64
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.Attachment.ID == "" || response.Data.Attachment.FileName != "原名.txt" || response.Data.Detail.Version != 2 {
		t.Fatal(w.Body.String(), err)
	}
	file := response.Data.Attachment.ID
	if w := call(http.MethodPost, "", body, key, space); w.Code != 201 {
		t.Fatal("bind retry", w.Code, w.Body.String())
	}
	var count int
	var status string
	if err := db.QueryRow(`SELECT count(*) FROM attachments WHERE entity_type='feedback' AND entity_id=$1`, id).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if err := db.QueryRow(`SELECT status FROM storage_objects WHERE id=$1`, object).Scan(&status); err != nil || status != "ACTIVE" {
		t.Fatal(status, err)
	}
	if w := call(http.MethodPost, "", strings.Replace(body, `"expectedVersion":1`, `"expectedVersion":2`, 1), key, space); w.Code != 409 {
		t.Fatal("key conflict", w.Code, w.Body.String())
	}
	submission := uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		return repo.NewFeedbackRepository(tx).CreateSubmission(context.Background(), &repo.FeedbackSubmissionRecord{ID: submission, FeedbackID: id, ModuleKey: "issueProcessing", Action: "submit_processing", SubmittedBy: actor, SubmittedVersion: 2, CycleNo: 1, NodeAttempt: 2, Snapshot: repo.JSONBytes(`{"data":{"rootCause":"已提交"},"attachmentIds":["` + file + `"]}`), OperationID: uuid.NewString()})
	})
	if err != nil {
		t.Fatal(err)
	}
	deleteKey := uuid.NewString()
	if w := call(http.MethodDelete, file, `{"expectedVersion":1}`, deleteKey, space); w.Code != 409 {
		t.Fatal("stale delete", w.Code, w.Body.String())
	}
	for i := 0; i < 2; i++ {
		if w := call(http.MethodDelete, file, `{"expectedVersion":2}`, deleteKey, space); w.Code != 200 {
			t.Fatal("delete/replay", w.Code, w.Body.String())
		}
	}
	if err := db.QueryRow(`SELECT count(*) FROM attachments WHERE id=$1 AND deleted_at IS NOT NULL`, file).Scan(&count); err != nil || count != 1 {
		t.Fatal("physical deletion", count, err)
	}
	r := feedbackAttachmentHTTPRequest("/api/attachments/"+file+"/download-url?submissionId="+submission, actor, space)
	r = pathvar.WithVars(r, map[string]string{"id": file})
	w = httptest.NewRecorder()
	GetAttachmentDownloadURLHandler(service)(w, r)
	if w.Code != 200 {
		t.Fatal("historical file lost", w.Code, w.Body.String())
	}
	if err := db.QueryRow(`SELECT count(*) FROM audit_logs WHERE resource_type='FEEDBACK' AND resource_id=$1 AND context->>'recordKind'='feedback_mutation'`, id).Scan(&count); err != nil || count != 2 {
		t.Fatal("mutation receipt duplication", count, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectType'='feedback' AND event_payload->>'objectId'=$1`, id).Scan(&count); err != nil || count != 2 {
		t.Fatal("outbox duplication", count, err)
	}
}
