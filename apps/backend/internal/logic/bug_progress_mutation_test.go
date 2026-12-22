package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBugProgressMutationRollsBackSourceWhenOutboxFails(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s := &svc.ServiceContext{DefaultDB: db, TaskProgress: taskprogress.NewService(db, nil), Config: config.Config{TaskProgress: config.TaskProgressConf{BugEnabled: true}}}
	bugID := "10000000-0000-4000-8000-000000000001"
	now := time.Now()
	rows := func(status string) *sqlmock.Rows {
		return sqlmock.NewRows([]string{"bug_id", "workspace_id", "status", "severity", "created_at", "progress_revision", "assignees"}).AddRow(bugID, "20000000-0000-4000-8000-000000000001", status, "major", now, 1, []byte(`[]`))
	}
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WithArgs(bugID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(bugID))
	mock.ExpectQuery("SELECT.*FROM bugs b").WithArgs(bugID).WillReturnRows(rows("new"))
	mock.ExpectExec("UPDATE bugs SET status").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("SELECT.*FROM bugs b").WithArgs(bugID).WillReturnRows(rows("handling"))
	mock.ExpectExec("UPDATE bugs SET progress_revision").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE bug_progress_current").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE bug_progress_abee_outbox").WillReturnResult(sqlmock.NewResult(0, 0))
	cause := errors.New("outbox unavailable")
	mock.ExpectExec("INSERT INTO bug_progress_trigger_outbox").WillReturnError(cause)
	mock.ExpectRollback()
	_, err = NewBugLogic(context.Background(), s).withBugProgressMutation(bugID, func(tx *BugLogic) (*types.BugData, error) {
		if tx.afterCommit == nil || !tx.strictRelatedWrites {
			t.Fatal("business writes/notifications must share transaction")
		}
		if err := tx.svcCtx.DefaultDB.Exec(`UPDATE bugs SET status='handling' WHERE id=?`, bugID).Error; err != nil {
			return nil, err
		}
		return &types.BugData{Id: bugID}, nil
	})
	if !errors.Is(err, cause) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugProgressWorkItemMutationRequiresSourceLock(t *testing.T) {
	for _, operation := range []string{"assignee", "delete"} {
		t.Run(operation, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			s := &svc.ServiceContext{DefaultDB: db, TaskProgress: taskprogress.NewService(db, nil).WithTransaction(db, nil), Config: config.Config{TaskProgress: config.TaskProgressConf{BugEnabled: true}}}
			stop := errors.New("cannot lock bug source")
			mock.ExpectQuery("SELECT bug_id::text FROM bug_work_items").WithArgs("wi-1").WillReturnRows(sqlmock.NewRows([]string{"bug_id"}).AddRow("bug-1"))
			mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WithArgs("bug-1").WillReturnError(stop)
			service := NewWorkItemService(context.Background(), s)
			// No work item store: the source lock must be acquired before reading
			// or writing the linked item, including Agent's transaction entry.
			if operation == "delete" {
				err = service.deleteRow("wi-1")
			} else {
				userID := "30000000-0000-4000-8000-000000000002"
				_, err = service.patchRow("wi-1", &types.PatchWorkItemRequest{AssigneeUserId: &userID})
			}
			if !errors.Is(err, stop) {
				t.Fatalf("err=%v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
