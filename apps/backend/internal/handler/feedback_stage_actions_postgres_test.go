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

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackStageActionsPostgresHTTP(t *testing.T) {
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
	for _, tc := range []struct{ kind, action, stage, step, target string }{
		{"suggestion", "accept", "pending_acceptance", "acceptance", "suggestion_evaluation"},
		{"issue", "accept", "pending_acceptance", "acceptance", "issue_evaluation"},
		{"suggestion", "resume", "processing", "suggestion_evaluation", "suggestion_evaluation"},
		{"issue", "resume", "pending_confirmation", "ts_confirmation", "ts_confirmation"},
	} {
		t.Run(tc.kind+"/"+tc.action, func(t *testing.T) {
			id := uuid.NewString()
			initialSubmissions := 0
			err := gdb.Transaction(func(tx *gorm.DB) error {
				r := repo.NewFeedbackRepository(tx)
				row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: tc.kind, Title: "受理与恢复 HTTP", CreatedBy: actor, UpdatedBy: actor}
				if err := r.Create(context.Background(), row); err != nil {
					return err
				}
				row.Stage, row.CurrentStep, row.NodeAttempt, row.CycleNo = tc.stage, tc.step, 4, 2
				module := "suggestionEvaluation"
				data := json.RawMessage(`{"conclusion":"无法判断","reply":"保留回复"}`)
				if tc.kind == "issue" {
					module, data = "issueEvaluation", json.RawMessage(`{"comment":"QC 保留"}`)
				}
				encoded, _ := json.Marshal(map[string]any{module: data})
				row.NodeData = repo.JSONBytes(encoded)
				if tc.action == "resume" {
					reason := "等待补充"
					row.IsSuspended, row.SuspendReason = true, &reason
					snapshot, _ := json.Marshal(map[string]any{"data": data, "attachmentIds": []string{}})
					submission := &repo.FeedbackSubmissionRecord{ID: uuid.NewString(), FeedbackID: id, ModuleKey: module, Action: "submit_evaluation", SubmittedBy: actor, SubmittedVersion: 1, CycleNo: 2, NodeAttempt: 3, OperationID: uuid.NewString(), Snapshot: repo.JSONBytes(snapshot)}
					if err := r.CreateSubmission(context.Background(), submission); err != nil {
						return err
					}
					validity, _ := json.Marshal(map[string]any{module: map[string]any{"submissionId": submission.ID, "submittedVersion": 1, "cycleNo": 2, "nodeAttempt": 3, "valid": true}})
					row.NodeResultValidity = repo.JSONBytes(validity)
					initialSubmissions = 1
				}
				return r.Save(context.Background(), row, 1)
			})
			if err != nil {
				t.Fatal(err)
			}
			service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb), Config: config.Config{FeedbackDemo: config.FeedbackDemoConf{Enabled: true, SpaceIDs: []string{space}}}}
			before, err := service.FeedbackRepo.FindOne(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			call := func(body, key, scope string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(http.MethodPost, "/api/feedbacks/"+id+"/actions", strings.NewReader(body))
				r = pathvar.WithVars(r, map[string]string{"id": id})
				r.Header.Set("Idempotency-Key", key)
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
				ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
				w := httptest.NewRecorder()
				ExecuteFeedbackActionHandler(service)(w, r.WithContext(ctx))
				return w
			}
			body := fmt.Sprintf(`{"action":%q,"expectedVersion":2}`, tc.action)
			key := uuid.NewString()
			for _, demoEnabled := range []bool{false, true} {
				service.Config.FeedbackDemo.Enabled = demoEnabled
				w := call(body, key, space)
				if tc.action == "accept" {
					if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"acceptorUserIds"`) {
						t.Fatal("creator must supply a missing acceptor", w.Code, w.Body.String())
					}
				} else if w.Code != http.StatusForbidden {
					t.Fatal("unassigned user was allowed to resume", w.Code, w.Body.String())
				}
			}
			role := "PD"
			if tc.kind == "issue" {
				role = "QC"
			}
			if tc.action == "resume" && tc.kind == "issue" {
				role = "TS"
			}
			if err := gdb.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: role, UserID: actor, CreatedBy: actor}).Error; err != nil {
				t.Fatal(err)
			}
			if w := call(body, key, uuid.NewString()); w.Code != 403 {
				t.Fatal("foreign space allowed action", w.Code, w.Body.String())
			}
			badFields := strings.TrimSuffix(body, "}") + `,"fields":{"confirmation":{"comment":"wrong node"}}}`
			if w := call(badFields, uuid.NewString(), space); w.Code != 400 {
				t.Fatal("accepted foreign module", w.Code, w.Body.String())
			}
			var w *httptest.ResponseRecorder
			if tc.kind == "issue" && tc.action == "accept" {
				type result struct {
					key      string
					response *httptest.ResponseRecorder
				}
				results := make(chan result, 2)
				for i := 0; i < 2; i++ {
					go func(operationKey string) { results <- result{operationKey, call(body, operationKey, space)} }(uuid.NewString())
				}
				for i := 0; i < 2; i++ {
					result := <-results
					if result.response.Code == 200 {
						if w != nil {
							t.Fatal("two competing actions succeeded")
						}
						key, w = result.key, result.response
					} else if result.response.Code != 409 || !strings.Contains(result.response.Body.String(), "VERSION_CONFLICT") {
						t.Fatal(result.response.Code, result.response.Body.String())
					}
				}
				if w == nil {
					t.Fatal("no competing action succeeded")
				}
			} else {
				w = call(body, key, space)
			}
			if w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			var response struct {
				Data struct {
					OperationID string
					Detail      struct {
						Stage, CurrentStep   string
						Version              int64
						CycleNo, NodeAttempt int
						IsSuspended          bool
					}
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			detail := response.Data.Detail
			stage, attempt := tc.stage, 4
			if tc.action == "accept" {
				stage, attempt = "processing", 5
			}
			if detail.Stage != stage || detail.CurrentStep != tc.target || detail.Version != 3 || detail.CycleNo != 2 || detail.NodeAttempt != attempt || detail.IsSuspended || response.Data.OperationID == "" {
				t.Fatal(w.Body.String())
			}
			after, err := service.FeedbackRepo.FindOne(context.Background(), id)
			if err != nil || after.SuspendReason != nil || string(before.NodeData) != string(after.NodeData) || string(before.NodeResultValidity) != string(after.NodeResultValidity) {
				t.Fatalf("stored results changed: %+v err=%v", after, err)
			}
			if replay := call(body, key, space); replay.Code != 200 || !strings.Contains(replay.Body.String(), response.Data.OperationID) {
				t.Fatal("replay", replay.Code, replay.Body.String())
			}
			if stale := call(body, uuid.NewString(), space); stale.Code != 409 || !strings.Contains(stale.Body.String(), "VERSION_CONFLICT") {
				t.Fatal(stale.Code, stale.Body.String())
			}
			currentBody := strings.Replace(body, `"expectedVersion":2`, `"expectedVersion":3`, 1)
			if invalid := call(currentBody, uuid.NewString(), space); invalid.Code != 409 || !strings.Contains(invalid.Body.String(), "INVALID_ACTION") {
				t.Fatal(invalid.Code, invalid.Body.String())
			}
			if changed := call(currentBody, key, space); changed.Code != 409 || !strings.Contains(changed.Body.String(), "OPERATION_CONFLICT") {
				t.Fatal(changed.Code, changed.Body.String())
			}
			if revoked := call(body, key, uuid.NewString()); revoked.Code != 403 {
				t.Fatal("replay ignored revoked access", revoked.Code, revoked.Body.String())
			}
			for _, q := range []string{`SELECT count(*) FROM feedback_node_submissions WHERE feedback_id=$1`, `SELECT count(*) FROM audit_logs WHERE resource_type='FEEDBACK' AND resource_id=$1`, `SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1`} {
				var count int
				if err := db.QueryRow(q, id).Scan(&count); err != nil {
					t.Fatal(err)
				}
				want := 1
				if strings.Contains(q, "feedback_node_submissions") {
					want = initialSubmissions
				}
				if count != want {
					t.Fatal("duplicate or missing effects", q, count, want)
				}
			}
		})
	}
}
