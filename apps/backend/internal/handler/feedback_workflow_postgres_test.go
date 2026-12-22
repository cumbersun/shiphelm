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
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackWorkflowPostgresHTTP(t *testing.T) {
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
	cases := []struct{ kind, conclusion string }{}
	for _, conclusion := range []string{"有效建议", "无效建议", "无法判断"} {
		cases = append(cases, struct{ kind, conclusion string }{"suggestion", conclusion})
	}
	for _, conclusion := range []string{"确认 Bug", "非 Bug", "无法判断"} {
		cases = append(cases, struct{ kind, conclusion string }{"issue", conclusion})
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+tc.conclusion, func(t *testing.T) {
			kind := tc.kind
			id := uuid.NewString()
			err := gdb.Transaction(func(tx *gorm.DB) error {
				row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: kind, Title: "流程 HTTP " + id, CreatedBy: actor, UpdatedBy: actor}
				if err := repo.NewFeedbackRepository(tx).Create(context.Background(), row); err != nil {
					return err
				}
				for _, role := range []string{"TS", "PD", "QC", "TSCHECK"} {
					if err := tx.Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: id, RoleCode: role, UserID: actor, CreatedBy: actor}).Error; err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			// Formal role mode, without the demo override. Any one member of the role submits.
			service := &svc.ServiceContext{DefaultDB: gdb, ModelStores: svc.NewModelStores(sqladapter.ModelConnFromDB(db), gdb), FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
			version := int64(1)
			call := func(action, fields, key string) *httptest.ResponseRecorder {
				body := fmt.Sprintf(`{"action":%q,"expectedVersion":%d,"fields":%s}`, action, version, fields)
				r := httptest.NewRequest(http.MethodPost, "/api/feedbacks/"+id+"/actions", strings.NewReader(body))
				r = pathvar.WithVars(r, map[string]string{"id": id})
				r.Header.Set("Idempotency-Key", key)
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, actor)
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
				w := httptest.NewRecorder()
				ExecuteFeedbackActionHandler(service)(w, r.WithContext(ctx))
				return w
			}
			run := func(action, fields, wantStage, wantStep string) {
				key := uuid.NewString()
				w := call(action, fields, key)
				if w.Code != 200 {
					t.Fatalf("%s: %d %s", action, w.Code, w.Body.String())
				}
				var body struct {
					Data struct {
						OperationID string
						Detail      struct {
							Stage, CurrentStep string
							Version            int64
						}
					}
				}
				if json.Unmarshal(w.Body.Bytes(), &body) != nil || body.Data.Detail.Stage != wantStage || body.Data.Detail.CurrentStep != wantStep || body.Data.Detail.Version != version+1 {
					t.Fatalf("%s %s", action, w.Body.String())
				}
				replay := call(action, fields, key)
				if replay.Code != 200 || !strings.Contains(replay.Body.String(), body.Data.OperationID) {
					t.Fatalf("replay %d %s", replay.Code, replay.Body.String())
				}
				version = body.Data.Detail.Version
			}
			step := "suggestion_evaluation"
			if kind == "issue" {
				step = "issue_evaluation"
			}
			run("accept", `{}`, "processing", step)
			if kind == "suggestion" {
				extra := ""
				if tc.conclusion != "无效建议" && tc.conclusion != "无法判断" {
					extra = `,"suggestionType":"配置修改","priority":"P1","complexity":"L3"`
				}
				run("submit_processing", fmt.Sprintf(`{"suggestionEvaluation":{"conclusion":%q,"reply":"解释原因"%s}}`, tc.conclusion, extra), "pending_confirmation", "ts_confirmation")
			} else {
				extra := ""
				if tc.conclusion == "确认 Bug" {
					bugID := uuid.NewString()
					if err := gdb.Exec("INSERT INTO bugs(id, bug_no, title, status, space_id, created_by) VALUES (?, ?, '已关闭关联 Bug', 'closed', ?, ?)", bugID, "BUG-"+bugID, space, actor).Error; err != nil {
						t.Fatal(err)
					}
					if err := gdb.Transaction(func(tx *gorm.DB) error {
						return repo.NewFeedbackRepository(tx).CreateLink(context.Background(), &repo.FeedbackLinkRecord{ID: uuid.NewString(), FeedbackID: id, BugID: &bugID, Source: "existing", CreatedBy: actor})
					}); err != nil {
						t.Fatal(err)
					}
					extra = `,"issueType":"代码类问题"`
				}
				fields := fmt.Sprintf(`{"issueEvaluation":{"engineeringConclusion":%q,"comment":"QC 评估"%s}}`, tc.conclusion, extra)
				run("submit_issue_evaluation", fields, "pending_confirmation", "ts_confirmation")
				if tc.conclusion == "确认 Bug" {
					run("return_processing", `{"confirmation":{"completed":false,"comment":"重新处理"}}`, "processing", "issue_evaluation")
					run("submit_issue_evaluation", fields, "pending_confirmation", "ts_confirmation")
				}
			}
			run("confirm_pass", `{"confirmation":{"completed":true,"comment":"已确认"}}`, "pending_review", "ts_review")
			missing := call("close", `{"review":{}}`, uuid.NewString())
			if missing.Code != 400 {
				t.Fatal("missing selections", missing.Code, missing.Body.String())
			}
			fields := `{"review":{"timeliness":"持续提升","timelinessDescription":"跟进及时性待改进","accuracy":"检查通过","resolutionRate":"持续提升","resolutionRateDescription":"继续提高解决率"}}`
			if kind == "issue" {
				fields = `{"review":{"timeliness":{"result":"持续提升","problemDescription":"跟进待改进"},"analysis":{"result":"检查通过"},"accuracy":{"result":"持续提升","problemDescription":"补充准确回复"},"reasonableness":{"result":"检查通过"},"productSuggestion":"无"}}`
			}
			run("close", fields, "closed", "closed")
			row, err := service.FeedbackRepo.FindOne(context.Background(), id)
			if err != nil || row.ClosedAt == nil || row.Resolution != nil {
				t.Fatal(row, err)
			}
			if closedAction := call("reopen", `{}`, uuid.NewString()); closedAction.Code != http.StatusBadRequest {
				t.Fatal("deleted reopen action accepted", closedAction.Code, closedAction.Body.String())
			}
			row, err = service.FeedbackRepo.FindOne(context.Background(), id)
			if err != nil || row.CycleNo != 1 || row.ClosedAt == nil || row.Stage != "closed" || row.Version != version {
				t.Fatal("closed state changed", row, err)
			}
			history, err := service.FeedbackRepo.Submissions(context.Background(), id, 0, "", 100)
			if err != nil {
				t.Fatal(err)
			}
			expected := 3
			if kind == "issue" && tc.conclusion == "确认 Bug" {
				expected = 5
			}
			if len(history) != expected {
				t.Fatalf("formal history/replay count=%d want=%d", len(history), expected)
			}
		})
	}
}

func TestFeedbackNotificationPostgresIntentIsAtomicAndReplaySafe(t *testing.T) {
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
	for _, kind := range []string{"suggestion", "issue"} {
		t.Run(kind, func(t *testing.T) {
			id, recipient, operationID, key := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			role := "PD"
			if kind == "issue" {
				role = "QC"
			}
			if _, err := db.Exec(`INSERT INTO users(id) VALUES($1)`, recipient); err != nil {
				t.Fatal(err)
			}
			if err := gdb.Transaction(func(tx *gorm.DB) error {
				if err := repo.NewFeedbackRepository(tx).Create(context.Background(), &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: kind, Title: "待办通知", CreatedBy: actor, UpdatedBy: actor}); err != nil {
					return err
				}
				for _, person := range []repo.FeedbackParticipantRecord{{ID: uuid.NewString(), FeedbackID: id, RoleCode: role, UserID: actor, CreatedBy: actor}, {ID: uuid.NewString(), FeedbackID: id, RoleCode: role, UserID: recipient, CreatedBy: actor}} {
					if err := tx.Create(&person).Error; err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
			ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, operationID)
			version := int64(1)
			request := logic.FeedbackActionRequest{Action: "accept", ExpectedVersion: &version}
			for i := 0; i < 2; i++ {
				if _, err := logic.ExecuteFeedbackAction(ctx, service, id, key, "notice:"+id, request); err != nil {
					t.Fatal(err)
				}
			}
			var count int
			if err := db.QueryRow(`SELECT count(*) FROM activity_outbox WHERE operation_id=$1`, operationID).Scan(&count); err != nil || count != 1 {
				t.Fatal("duplicate notification intent", count, err)
			}
			var payload []byte
			if err := db.QueryRow(`SELECT event_payload FROM activity_outbox WHERE operation_id=$1`, operationID).Scan(&payload); err != nil {
				t.Fatal(err)
			}
			var event logic.CreateActivityEventCommand
			if err := json.Unmarshal(payload, &event); err != nil || event.FeedbackNotification == nil || len(event.FeedbackNotification.RecipientIDs) != 2 || event.FeedbackNotification.SpaceID != space {
				t.Fatalf("wrong committed notice: %s err=%v", payload, err)
			}
			// An operator who also owns the next node must receive the notice too.
			recipients := map[string]bool{}
			for _, uid := range event.FeedbackNotification.RecipientIDs {
				recipients[uid] = true
			}
			if !recipients[actor] || !recipients[recipient] {
				t.Fatal("next-node assignees missing from notice", event.FeedbackNotification.RecipientIDs)
			}
			if _, err := db.Exec(`CREATE OR REPLACE FUNCTION feedback_notice_fail_audit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.action_type IN ('submit_processing','submit_issue_evaluation') THEN RAISE EXCEPTION 'forced notice audit failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER feedback_notice_fail_audit BEFORE INSERT ON audit_logs FOR EACH ROW EXECUTE FUNCTION feedback_notice_fail_audit()`); err != nil {
				t.Fatal(err)
			}
			defer db.Exec(`DROP TRIGGER IF EXISTS feedback_notice_fail_audit ON audit_logs; DROP FUNCTION IF EXISTS feedback_notice_fail_audit()`)
			failedOperation := uuid.NewString()
			ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, failedOperation)
			version = 2
			conclusion, reply := "无效建议", "处理说明"
			failedRequest := logic.FeedbackActionRequest{Action: "submit_processing", ExpectedVersion: &version, Fields: logic.FeedbackActionFields{SuggestionEvaluation: &types.FeedbackSuggestionEvaluation{Conclusion: &conclusion, Reply: &reply}}}
			if kind == "issue" {
				conclusion := "非 Bug"
				failedRequest = logic.FeedbackActionRequest{Action: "submit_issue_evaluation", ExpectedVersion: &version, Fields: logic.FeedbackActionFields{IssueEvaluation: &types.FeedbackIssueEvaluation{EngineeringConclusion: &conclusion, Comment: &reply}}}
			}
			if _, err := logic.ExecuteFeedbackAction(ctx, service, id, uuid.NewString(), "failed-notice:"+id, failedRequest); err == nil {
				t.Fatal("audit failure returned success")
			}
			if err := db.QueryRow(`SELECT count(*) FROM activity_outbox WHERE operation_id=$1`, failedOperation).Scan(&count); err != nil || count != 0 {
				t.Fatal("notification escaped rollback", count, err)
			}
			row, err := service.FeedbackRepo.FindOne(ctx, id)
			if err != nil || row.Version != 2 {
				t.Fatal("business write escaped rollback", row, err)
			}
		})
	}
}
