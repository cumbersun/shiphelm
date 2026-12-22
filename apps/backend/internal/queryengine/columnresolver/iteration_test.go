package columnresolver

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newIterationMockDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return db, mock
}

func TestIterationResolverDefaultKeepsPlainName(t *testing.T) {
	db, mock := newIterationMockDB(t)
	mock.ExpectQuery(`FROM "iterations"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "year", "name", "start_date", "end_date"}).
			AddRow("it-1", 2026, "Week31", time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)))

	got, err := (&IterationResolver{DB: db}).Resolve(context.Background(), []string{"it-1"}, queryengine.ResolveArgs{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got["it-1"] != "2026Week31" {
		t.Fatalf("got %q", got["it-1"])
	}
}

func TestGroupRegistryIterationIncludesDateRange(t *testing.T) {
	db, mock := newIterationMockDB(t)
	mock.ExpectQuery(`FROM "iterations"`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "year", "name", "start_date", "end_date"}).
			AddRow("it-1", 2026, "Week31", time.Date(2026, 8, 3, 0, 0, 0, 0, time.UTC), time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC)))

	resolver := NewGroupRegistry(db)[queryengine.DictResolverTypeIteration]
	got, err := resolver.Resolve(context.Background(), []string{"it-1"}, queryengine.ResolveArgs{})
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got["it-1"] != "2026Week31（8.3～8.10）" {
		t.Fatalf("got %q", got["it-1"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
