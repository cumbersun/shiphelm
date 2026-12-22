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
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackAttachmentPostgresHTTPCurrentAndHistoricalRead(t *testing.T) {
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
	id, objectID, fileID, processingFileID, draftID, draftFileID, submissionID := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		if err := r.Create(context.Background(), &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "反馈附件读取", CreatedBy: actor, UpdatedBy: actor}); err != nil {
			return err
		}
		for _, object := range []struct{ id, status string }{{objectID, "ACTIVE"}, {draftID, "DRAFT"}} {
			if err := tx.Exec(`INSERT INTO storage_objects(id,provider,bucket,object_key,status,created_by,size_bytes,content_type) VALUES(?,'s3','feedback-tests',?,?,?,42,'text/html')`, object.id, "feedback/"+object.id+".html", object.status, actor).Error; err != nil {
				return err
			}
		}
		for _, file := range []struct{ id, object, module string }{{fileID, objectID, "description"}, {processingFileID, objectID, "issueProcessing"}, {draftFileID, draftID, "description"}} {
			if err := tx.Exec(`INSERT INTO attachments(id,entity_type,entity_id,file_url,file_name,storage_object_id,module_key,created_by) VALUES(?,'feedback',?,'https://private.example.test/must-not-use','反馈附件.html',?,?,?)`, file.id, id, file.object, file.module, actor).Error; err != nil {
				return err
			}
		}
		snapshot, _ := json.Marshal(map[string]any{"data": map[string]any{"rootCause": "处理结果"}, "attachmentIds": []string{processingFileID}})
		return r.CreateSubmission(context.Background(), &repo.FeedbackSubmissionRecord{ID: submissionID, FeedbackID: id, ModuleKey: "issueProcessing", Action: "submit_processing", SubmittedBy: actor, SubmittedVersion: 2, CycleNo: 1, NodeAttempt: 2, Snapshot: repo.JSONBytes(snapshot), OperationID: uuid.NewString()})
	})
	if err != nil {
		t.Fatal(err)
	}
	storage := &feedbackAttachmentHTTPStorage{}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), StorageClient: storage, ModelStores: svc.ModelStores{AttachmentsModel: model.NewAttachmentsModel(sqlx.NewSqlConnFromDB(db))}}
	call := func(handler http.HandlerFunc, url, file string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r = pathvar.WithVars(r, map[string]string{"id": file})
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
		w := httptest.NewRecorder()
		handler(w, r.WithContext(ctx))
		return w
	}
	w := call(ListAttachmentsHandler(service), "/api/attachments?entityType=feedback&entityId="+id+"&pageSize=1", "")
	var list struct {
		Data struct {
			List  []map[string]any `json:"list"`
			Total int              `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || len(list.Data.List) != 1 || list.Data.Total != 2 || strings.Contains(w.Body.String(), "fileUrl") {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	w = call(ListAttachmentsHandler(service), "/api/attachments?entityType=feedback&entityId="+id+"&moduleKey=issueProcessing", "")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || list.Data.Total != 1 || list.Data.List[0]["id"] != processingFileID {
		t.Fatal(w.Code, w.Body.String(), err)
	}
	w = call(GetAttachmentContentHandler(service), "/api/attachments/"+fileID+"/content", fileID)
	if w.Code != 200 || w.Body.String() != "<h1>反馈附件</h1>" {
		t.Fatal(w.Code, w.Body.String())
	}
	if _, err := db.Exec(`UPDATE attachments SET deleted_at=now(),deleted_by=$1 WHERE id=$2`, actor, processingFileID); err != nil {
		t.Fatal(err)
	}
	w = call(GetAttachmentDownloadURLHandler(service), "/api/attachments/"+processingFileID+"/download-url", processingFileID)
	if w.Code != 404 {
		t.Fatal("unbound current reference allowed", w.Code, w.Body.String())
	}
	w = call(GetAttachmentDownloadURLHandler(service), "/api/attachments/"+processingFileID+"/download-url?submissionId="+submissionID, processingFileID)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"url":"https://objects.example.test/signed"`) {
		t.Fatal("historical reference lost", w.Code, w.Body.String())
	}
	w = call(GetAttachmentDownloadURLHandler(service), "/api/attachments/"+fileID+"/download-url?submissionId="+submissionID, fileID)
	if w.Code != 404 {
		t.Fatal("same object granted access to different binding", w.Code, w.Body.String())
	}
	w = call(GetAttachmentDownloadURLHandler(service), "/api/attachments/"+draftFileID+"/download-url", draftFileID)
	if w.Code != 404 {
		t.Fatal("draft object signed", w.Code, w.Body.String())
	}
	if _, err := db.Exec(`UPDATE storage_objects SET deleted_at=now() WHERE id=$1`, objectID); err != nil {
		t.Fatal(err)
	}
	w = call(GetAttachmentContentHandler(service), "/api/attachments/"+processingFileID+"/content?submissionId="+submissionID, processingFileID)
	if w.Code != 404 {
		t.Fatal("deleted historical object served", w.Code, w.Body.String())
	}
}
