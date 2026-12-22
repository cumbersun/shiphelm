package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/acceptance"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the formal submission transaction, then fail the unchanged work-item
// completion dependency. Submission must commit without any review-only columns;
// the later dependency error must propagate rather than being reported as success.
func TestAcceptanceReportSubmitWithoutReviewProvenance(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	work, req, actor, report := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	now := time.Now().UTC()
	item := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "requirement_id", "title", "node_title", "status", "assignee_user_id", "is_pd_assignee"}).AddRow(work, req, "PD验收", "测试验证", "in_progress", actor, true)
	}
	loaded := func(version, submissions int) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "work_item_id", "requirement_id", "environment", "content", "checklist_template_version", "version", "submission_count", "last_submitted_at", "last_submitted_content", "updated_at"}).AddRow(report, work, req, "test", `{"resultHtml":"submitted"}`, 1, version, submissions, now, `{"resultHtml":"submitted"}`, now)
	}
	mock.ExpectQuery(`(?s)SELECT wi.id.*FROM public.work_items wi`).WithArgs(work).WillReturnRows(item())
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id::text FROM work_items`).WithArgs(work).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(work))
	mock.ExpectQuery(`(?s)SELECT wi.id.*FROM public.work_items wi`).WithArgs(work).WillReturnRows(item())
	mock.ExpectQuery(`(?s)SELECT id, work_item_id.*FROM public.work_item_acceptance_reports`).WithArgs(work).WillReturnRows(loaded(1, 1))
	mock.ExpectExec(`UPDATE public.work_item_acceptance_reports`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM public.work_item_acceptance_reports`).WithArgs(work).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(report))
	mock.ExpectExec(`DELETE FROM public.work_item_acceptance_report_bugs`).WithArgs(report).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`(?s)SELECT id, work_item_id.*FROM public.work_item_acceptance_reports`).WithArgs(work).WillReturnRows(loaded(2, 2))
	mock.ExpectCommit()
	failure := errors.New("completion transaction unavailable")
	mock.ExpectBegin().WillReturnError(failure)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	service := &svc.ServiceContext{DefaultDB: db}
	service.RequirementsModel = &acceptanceReportReadBoundary{onRead: func() error { return nil }}
	_, err = NewAcceptanceReportLogic(ctx, service).Save(work, acceptance.SaveReportRequest{Content: json.RawMessage(`{"resultHtml":"submitted"}`), ExpectedVersion: 1, Submit: true})
	if !errors.Is(err, failure) {
		t.Fatal("submission did not reach the original completion boundary", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
