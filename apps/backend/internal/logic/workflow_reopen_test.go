package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"testing"
)

func TestWorkflowTerminalTaskRequiresExplicitNodeReopen(t *testing.T) {
	for _, status := range []string{"completed", "cancelled", "skipped"} {
		for _, explicit := range []bool{false, true} {
			t.Run(status+map[bool]string{true: "/node", false: "/ordinary"}[explicit], func(t *testing.T) {
				sqlDB, mock, err := sqlmock.New()
				if err != nil {
					t.Fatal(err)
				}
				defer sqlDB.Close()
				db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
				if err != nil {
					t.Fatal(err)
				}
				ctx := context.Background()
				if explicit {
					ctx = context.WithValue(ctx, workflowReopenKey{}, true)
				}
				service := NewWorkItemService(ctx, &svc.ServiceContext{DefaultDB: db})
				mock.ExpectQuery("SELECT status,COALESCE").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"status", "publication_id"}).AddRow(status, "publication"))
				if status == "completed" && !explicit {
					mock.ExpectQuery("SELECT workflow_task_is_unfinished").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"eligible"}).AddRow(false))
				}
				if explicit {
					mock.ExpectQuery("SELECT count").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
				}
				err = service.checkWorkflowTaskStatusChange(&model.WorkItems{Id: "task", Status: status}, "in_progress")
				if explicit && err != nil {
					t.Fatal(err)
				}
				if !explicit && err != ErrWorkItemWorkflowReopen {
					t.Fatalf("ordinary status change allowed: %v", err)
				}
				if err = mock.ExpectationsWereMet(); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestWorkflowUnfinishedTaskCanCancelCompletion(t *testing.T) {
	for _, eligible := range []bool{true, false} {
		t.Run(map[bool]string{true: "unfinished", false: "completed_workflow"}[eligible], func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			service := NewWorkItemService(context.Background(), &svc.ServiceContext{DefaultDB: db})
			mock.ExpectQuery("SELECT status,COALESCE").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"status", "publication_id"}).AddRow("completed", "publication"))
			mock.ExpectQuery("SELECT workflow_task_is_unfinished").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"eligible"}).AddRow(eligible))
			if eligible {
				mock.ExpectQuery("SELECT count").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			}
			err = service.checkWorkflowTaskStatusChange(&model.WorkItems{Id: "task", Status: "completed"}, "in_progress")
			if eligible && err != nil {
				t.Fatal(err)
			}
			if !eligible && err != ErrWorkItemWorkflowReopen {
				t.Fatalf("expected locked workflow: %v", err)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWorkflowManualCompletionIgnoresHistoricalCancellation(t *testing.T) {
	for _, status := range []string{"pending", "in_progress", "completed", "cancelled", "skipped"} {
		t.Run(status, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.WithValue(context.Background(), workflowManualCompletionKey{}, "task")
			service := NewWorkItemService(ctx, &svc.ServiceContext{DefaultDB: db})
			mock.ExpectQuery("SELECT status,COALESCE").WithArgs("task").WillReturnRows(sqlmock.NewRows([]string{"status", "publication_id"}).AddRow(status, "publication"))
			if err := service.checkWorkflowTaskStatusChange(&model.WorkItems{Id: "task", Status: status}, "completed"); err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
