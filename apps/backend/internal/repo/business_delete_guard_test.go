package repo

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newBusinessDeleteGuardDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}

func TestBusinessDeletePreventsDeletingParentWithInactiveChild(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business" WHERE parent_id = \$1 AND deleted_at IS NULL`).
		WithArgs("parent-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()

	err := NewBusinessRepository(db).Delete(context.Background(), "parent-1", "")
	if !errors.Is(err, ErrBusinessHasChildren) {
		t.Fatalf("Delete() error = %v, want ErrBusinessHasChildren", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessDeletePreventsDeletingBusinessWithModule(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business" WHERE parent_id = \$1 AND deleted_at IS NULL`).
		WithArgs("business-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business_modules" WHERE business_id = \$1 AND deleted_at IS NULL`).
		WithArgs("business-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectRollback()

	err := NewBusinessRepository(db).Delete(context.Background(), "business-1", "")
	if !errors.Is(err, ErrBusinessHasModules) {
		t.Fatalf("Delete() error = %v, want ErrBusinessHasModules", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBusinessDeleteConflictCountsIncludeChildrenAndModules(t *testing.T) {
	db, mock, closeDB := newBusinessDeleteGuardDB(t)
	defer closeDB()

	mock.ExpectQuery(`SELECT count\(\*\) FROM "business" WHERE parent_id = \$1 AND deleted_at IS NULL`).
		WithArgs("business-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
	mock.ExpectQuery(`SELECT count\(\*\) FROM "business_modules" WHERE business_id = \$1 AND deleted_at IS NULL`).
		WithArgs("business-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	checker, ok := NewBusinessRepository(db).(BusinessDeleteConflictChecker)
	if !ok {
		t.Fatal("business repository does not implement BusinessDeleteConflictChecker")
	}
	counts, err := checker.GetDeleteConflictCounts(context.Background(), "business-1")
	if err != nil {
		t.Fatalf("GetDeleteConflictCounts() error = %v", err)
	}
	if counts.ChildrenCount != 2 || counts.ModulesCount != 3 {
		t.Fatalf("GetDeleteConflictCounts() = %#v, want 2 children and 3 modules", counts)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
