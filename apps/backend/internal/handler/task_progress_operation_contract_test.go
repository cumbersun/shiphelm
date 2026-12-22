package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPutTaskProgressOperationCommentContract(t *testing.T) {
	for _, tc := range []struct {
		name        string
		kind        string
		shouldWrite bool
		wantStatus  int
	}{
		{"operation accepts false", "operation", false, http.StatusOK},
		{"operation accepts old producer true", "operation", true, http.StatusOK},
		{"delivery still requires daily comment", "delivery", false, http.StatusBadRequest},
		{"missing kind cannot bypass daily policy", "", false, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			service := taskprogress.NewService(db, nil)
			mock.ExpectQuery(`(?s)SELECT wi.id::text AS work_item_id.*FROM work_items wi`).WithArgs("work-1").
				WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "workspace_id", "assignee_user_id", "status", "task_kind"}).
					AddRow("work-1", "space-1", "user-1", "pending", tc.kind))
			if tc.wantStatus == http.StatusOK {
				mock.ExpectBegin()
				mock.ExpectQuery(`(?s)SELECT result_id::text AS result_id.*FROM task_progress_current`).WithArgs("work-1").
					WillReturnRows(sqlmock.NewRows([]string{"result_id"}))
				mock.ExpectExec(`INSERT INTO task_progress_result_history`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`INSERT INTO task_progress_current`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectCommit()
			}
			// The wire contract has no taskKind: Backend must use its own latest context.
			body := fmt.Sprintf(`{
				"workspaceId":"space-1","workItemId":"work-1","calculationId":"calc-1","engineGeneration":2,
				"contextFetchedAt":"2026-10-20T00:00:00Z","evaluatedAt":"2026-10-20T00:00:01Z",
				"triggerType":"DAILY_SCAN","triggerOperation":"NONE","triggerLocalDate":"2026-10-20",
				"result":{"ruleId":"R13","ruleVersion":"v1","resultType":"ACTION_REQUIRED","urgency":"YELLOW",
					"nextHandlerUserId":"user-1","actionRequired":true,"actionCode":"FINISH_TODAY",
					"actionText":"请于今天完成任务","reasonText":"任务今天截止","semanticHash":"hash-1"},
				"aiPluginStatus":"NOT_APPLICABLE","contextCompleteness":"COMPLETE",
				"abeeComment":{"shouldWrite":%t,"reason":"OPERATION_TASK_NOT_REQUIRED"}
			}`, tc.shouldWrite)
			request := httptest.NewRequest(http.MethodPut, "/internal/v1/task-progress/work-items/work-1/result", strings.NewReader(body))
			request = pathvar.WithVars(request, map[string]string{"workItemId": "work-1"})
			recorder := httptest.NewRecorder()
			PutTaskProgressResultHandler(&svc.ServiceContext{TaskProgress: service})(recorder, request)
			if recorder.Code != tc.wantStatus {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			if tc.wantStatus == http.StatusOK {
				var response taskprogress.ResultResponse
				if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
					t.Fatal(err)
				}
				if response.ResultID == "" || response.EngineGeneration != 2 || response.AbeeProjectionStatus != "NOT_REQUIRED" || response.AbeeLocatable || response.AbeeCommentID != "" {
					t.Fatalf("response=%+v", response)
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
