package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestTaskProgressUnavailableTargetErrorContract(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/internal/v1/task-progress/work-items/bug-1/context", nil)
	recorder := httptest.NewRecorder()
	writeTaskProgressError(request, recorder, taskprogress.ErrNotFound)
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if recorder.Code != http.StatusNotFound || body.Code != 404 || body.Message != "task progress work item not found" {
		t.Fatalf("unavailable-target contract: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestPostTaskProgressManualReplayAcceptsKnownWorkItem(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	service := taskprogress.NewService(db, nil)
	service.SetWorkers(taskprogress.NewTriggerWorker(db, manualTriggerPublisher{}, time.Second), nil)
	service.EnableTriggers()
	mock.ExpectQuery(`(?s)SELECT p.space_id::text.*FROM work_items wi`).WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{"workspace_id", "work_item_id", "requirement_id"}).AddRow("space-1", "work-1", "req-1"))

	request := httptest.NewRequest(http.MethodPost, "/internal/v1/task-progress/work-items/work-1/replay", nil)
	request = pathvar.WithVars(request, map[string]string{"workItemId": "work-1"})
	recorder := httptest.NewRecorder()
	PostTaskProgressManualReplayHandler(&svc.ServiceContext{TaskProgress: service})(recorder, request)

	if recorder.Code != http.StatusAccepted {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

type manualTriggerPublisher struct{}

func (manualTriggerPublisher) Publish(context.Context, []byte, []byte, string) error { return nil }
func (manualTriggerPublisher) Close() error                                          { return nil }
