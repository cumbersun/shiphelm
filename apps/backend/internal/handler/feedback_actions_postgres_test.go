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

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackActionPostgresHTTPReturnProcessingAndReplay(t *testing.T) {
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
	if _, err := db.Exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS username TEXT NOT NULL DEFAULT '测试用户', ADD COLUMN IF NOT EXISTS avatar_url TEXT, ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMPTZ`); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id, qcID, processingID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "退回动作 HTTP", CreatedBy: actor, UpdatedBy: actor}
		if err := r.Create(context.Background(), row); err != nil {
			return err
		}
		for i, item := range []repo.FeedbackSubmissionRecord{
			{ID: qcID, FeedbackID: id, ModuleKey: "issueEvaluation", Action: "submit_issue_evaluation", NodeAttempt: 2, Snapshot: repo.JSONBytes(`{"data":{"comment":"QC 保留"},"attachmentIds":[]}`)},
			{ID: processingID, FeedbackID: id, ModuleKey: "issueProcessing", Action: "submit_processing", NodeAttempt: 3, Snapshot: repo.JSONBytes(`{"data":{"rootCause":"原处理根因"},"attachmentIds":[]}`)},
		} {
			item.SubmittedBy = actor
			item.SubmittedVersion = int64(i + 1)
			item.CycleNo = 1
			item.OperationID = uuid.NewString()
			if err := r.CreateSubmission(context.Background(), &item); err != nil {
				return err
			}
		}
		row.Stage, row.CurrentStep, row.NodeAttempt = "pending_confirmation", "ts_confirmation", 4
		row.NodeData = repo.JSONBytes(`{"issueEvaluation":{"engineeringConclusion":"非 Bug","comment":"QC 保留"},"issueProcessing":{"rootCause":"原处理根因"},"confirmation":{"comment":"旧意见"}}`)
		validity, _ := json.Marshal(map[string]any{"issueEvaluation": map[string]any{"submissionId": qcID, "submittedVersion": 1, "cycleNo": 1, "nodeAttempt": 2, "valid": true}, "issueProcessing": map[string]any{"submissionId": processingID, "submittedVersion": 2, "cycleNo": 1, "nodeAttempt": 3, "valid": true}})
		row.NodeResultValidity = repo.JSONBytes(validity)
		return r.Save(context.Background(), row, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb), Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{space}}}}
	call := func(body, key, scope string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/feedbacks/"+id+"/actions", strings.NewReader(body))
		r = pathvar.WithVars(r, map[string]string{"id": id})
		r.Header.Set("Idempotency-Key", key)
		r.Header.Set("Origin", "https://gate-codriver-test.gatexsecurity.com")
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		w := httptest.NewRecorder()
		ExecuteFeedbackActionHandler(service)(w, r.WithContext(ctx))
		return w
	}
	body := `{"action":"return_processing","expectedVersion":2,"fields":{"confirmation":{"completed":false,"comment":"重新处理"}}}`
	key := uuid.NewString()
	service.Config.FeedbackDemo.Enabled = false
	if w := call(body, key, space); w.Code != 403 {
		t.Fatal("default mode permitted node execution", w.Code, w.Body.String())
	}
	service.Config.FeedbackDemo.Enabled = true
	if w := call(body, key, space); w.Code != http.StatusForbidden {
		t.Fatal("demo bypassed unassigned role", w.Code, w.Body.String())
	}
	for _, role := range []string{"TS", "QC"} {
		if err := gdb.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: role, UserID: actor, CreatedBy: actor}).Error; err != nil {
			t.Fatal(err)
		}
	}
	if w := call(body, key, uuid.NewString()); w.Code != 403 {
		t.Fatal("foreign space write", w.Code, w.Body.String())
	}
	w := call(body, key, space)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var response struct {
		Data struct {
			OperationID string `json:"operationId"`
			Detail      struct {
				Stage, CurrentStep   string
				Version              int64
				CycleNo, NodeAttempt int
				NodeResults          map[string]json.RawMessage
				NodeResultValidity   map[string]struct {
					SubmissionID string
					Valid        bool
				}
			} `json:"detail"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	var origin string
	if err := db.QueryRow(`SELECT event_payload#>>'{feedbackCardNotification,baseURL}' FROM activity_outbox WHERE event_payload->>'objectId'=$1`, id).Scan(&origin); err != nil || origin != "https://gate-codriver-test.gatexsecurity.com" {
		t.Fatal("HTTP origin not frozen in notification", origin, err)
	}
	detail := response.Data.Detail
	if detail.Stage != "processing" || detail.CurrentStep != "issue_evaluation" || detail.Version != 3 || detail.CycleNo != 1 || detail.NodeAttempt != 5 || detail.NodeResultValidity["issueEvaluation"].Valid || detail.NodeResultValidity["issueProcessing"].Valid || detail.NodeResultValidity["confirmation"].Valid || response.Data.OperationID == "" {
		t.Fatal(w.Body.String())
	}
	if !strings.Contains(string(detail.NodeResults["issueEvaluation"]), "QC 保留") || !strings.Contains(string(detail.NodeResults["issueProcessing"]), "原处理根因") || !strings.Contains(string(detail.NodeResults["confirmation"]), "重新处理") {
		t.Fatal(w.Body.String())
	}
	replay := call(body, key, space)
	if replay.Code != 200 || !strings.Contains(replay.Body.String(), response.Data.OperationID) {
		t.Fatal("replay", replay.Code, replay.Body.String())
	}
	if w := call(strings.Replace(body, "重新处理", "不同内容", 1), key, space); w.Code != 409 || !strings.Contains(w.Body.String(), "OPERATION_CONFLICT") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call(body, uuid.NewString(), space); w.Code != 409 || !strings.Contains(w.Body.String(), "VERSION_CONFLICT") || !strings.Contains(w.Body.String(), `"currentVersion":3`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call(strings.Replace(body, `"expectedVersion":2`, `"expectedVersion":3`, 1), uuid.NewString(), space); w.Code != 409 || !strings.Contains(w.Body.String(), "INVALID_ACTION") {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call(body, key, uuid.NewString()); w.Code != 403 {
		t.Fatal("replay ignored revoked access", w.Code, w.Body.String())
	}
	for _, query := range []string{`SELECT count(*) FROM feedback_node_submissions WHERE feedback_id=$1`, `SELECT count(*) FROM audit_logs WHERE resource_type='FEEDBACK' AND resource_id=$1`, `SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1`} {
		var count int
		if err := db.QueryRow(query, id).Scan(&count); err != nil {
			t.Fatal(err)
		}
		want := 1
		if strings.Contains(query, "feedback_node_submissions") {
			want = 3
		}
		if count != want {
			t.Fatal("duplicate effects", query, count)
		}
	}
}
