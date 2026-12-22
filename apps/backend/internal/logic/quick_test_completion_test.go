package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestQuickTestCompletionLoadsSavedTemplateAndSkipsReportLookup(t *testing.T) {
	for _, quick := range []bool{true, false} {
		t.Run(map[bool]string{true: "quick", false: "regular"}[quick], func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			template := "常规需求"
			if quick {
				template = "快速优化需求"
			}
			mock.ExpectQuery(`(?s)SELECT wi.id.*r.template_name_snapshot.*FROM public.work_items wi.*LEFT JOIN public.requirements r`).WithArgs("task-test").WillReturnRows(
				sqlmock.NewRows([]string{"id", "requirement_id", "title", "node_title", "template_name", "is_pd_assignee"}).AddRow("task-test", "req", "测试验证", "测试验证", template, true),
			)
			if !quick {
				mock.ExpectQuery(`(?s)SELECT id, work_item_id.*FROM public.work_item_acceptance_reports`).WithArgs("task-test").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}
			err = ensureAcceptanceWorkItemCanComplete(context.Background(), &svc.ServiceContext{DefaultDB: db}, "task-test")
			if quick && err != nil {
				t.Fatalf("quick test cannot complete: %v", err)
			}
			if !quick && !errors.Is(err, ErrAcceptanceReportRequiredForCompletion) {
				t.Fatalf("regular completion = %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestQuickTestWorkflowCompletionPreparesAuditedManualReceipt(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)SELECT wi.id.*FOR UPDATE OF wi`).WithArgs("task-test").WillReturnRows(
		sqlmock.NewRows([]string{"id", "requirement_id", "node_title", "template_name", "publication_id", "assignee_user_id", "status", "updated_at"}).AddRow("task-test", "req", "测试验证", "快速优化需求", "publication", "actor", "pending", time.Now()),
	)
	mock.ExpectExec(`INSERT INTO workflow_manual_completions`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SELECT set_config`).WithArgs("task-test").WillReturnResult(sqlmock.NewResult(0, 1))
	service := NewWorkItemService(context.WithValue(context.Background(), ctxkey.UserIDKey, "actor"), &svc.ServiceContext{DefaultDB: db})
	status := "completed"
	prepared, err := service.prepareQuickAcceptanceWorkflowCompletion("task-test", &types.PatchWorkItemRequest{Status: &status})
	if err != nil || !prepared {
		t.Fatalf("prepared=%v, err=%v", prepared, err)
	}
	if service.ctx.Value(workflowManualCompletionKey{}) != "task-test" {
		t.Fatal("manual completion must be scoped to this task")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestQuickReleaseAndHistoricalAcceptanceSkipReportLookup(t *testing.T) {
	for _, task := range []struct{ title, node string }{{"发布", "生产发布"}, {"PD预发验收", "预发验证"}, {"PD验收", "自定义节点"}} {
		t.Run(task.title, func(t *testing.T) {
			conn, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(`(?s)SELECT wi.id.*r.template_name_snapshot.*FROM public.work_items wi.*LEFT JOIN public.requirements r`).WithArgs("task").WillReturnRows(
				sqlmock.NewRows([]string{"id", "title", "node_title", "template_name", "is_pd_assignee"}).AddRow("task", task.title, task.node, "快速优化", true))
			if err := ensureAcceptanceWorkItemCanComplete(context.Background(), &svc.ServiceContext{DefaultDB: db}, "task"); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
