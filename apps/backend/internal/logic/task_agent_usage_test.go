package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRecordGenericTaskAgentUsageIncrementsSelectedAgents(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("sqlmock.New() error = %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE "agents" SET "call_count"=COALESCE\(call_count, 0\) \+ 1 WHERE id IN \(\$1,\$2\) AND deleted_at IS NULL`).
		WithArgs("agent-1", "agent-2").
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectCommit()

	logic := NewTaskLogic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	if err := logic.recordAgentUsage([]string{"agent-1", "agent-2"}); err != nil {
		t.Fatalf("recordAgentUsage() error = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet database expectations: %v", err)
	}
}

func TestRecordGenericTaskAgentUsageSkipsEmptySelection(t *testing.T) {
	logic := NewTaskLogic(context.Background(), &svc.ServiceContext{})
	if err := logic.recordAgentUsage(nil); err != nil {
		t.Fatalf("recordAgentUsage(nil) error = %v", err)
	}
}
