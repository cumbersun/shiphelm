package handler

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func newAgentFavoriteSQLMock(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatalf("open sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatalf("unmet sql expectations: %v", err)
		}
		_ = sqlDB.Close()
	})
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open gorm: %v", err)
	}
	return db, mock
}

func TestLoadAgentFavoriteStatsMapsCountsAndCurrentUser(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectQuery(`SELECT agent_id, user_id FROM "agent_favorites" WHERE agent_id in \(\$1,\$2\)`).
		WithArgs("agent-1", "agent-2").
		WillReturnRows(sqlmock.NewRows([]string{"agent_id", "user_id"}).
			AddRow("agent-1", "user-1").AddRow("agent-1", "user-2").AddRow("agent-2", "user-2"))

	stats, err := loadAgentFavoriteStats(context.Background(), &svc.ServiceContext{DefaultDB: db}, "user-1", []string{"agent-1", "agent-2"})
	if err != nil {
		t.Fatalf("load stats: %v", err)
	}
	if stats["agent-1"].Count != 2 || !stats["agent-1"].IsFavorited {
		t.Fatalf("agent-1 stats = %#v", stats["agent-1"])
	}
	if stats["agent-2"].Count != 1 || stats["agent-2"].IsFavorited {
		t.Fatalf("agent-2 stats = %#v", stats["agent-2"])
	}
}

func TestLoadAgentFavoriteStatsReturnsDatabaseFailure(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectQuery(`SELECT agent_id, user_id FROM "agent_favorites"`).
		WillReturnError(errors.New("database unavailable"))
	if _, err := loadAgentFavoriteStats(context.Background(), &svc.ServiceContext{DefaultDB: db}, "user-1", []string{"agent-1"}); err == nil {
		t.Fatal("expected database failure")
	}
}

func TestSetAgentFavoriteRowPersistsAndRefreshesCount(t *testing.T) {
	db, mock := newAgentFavoriteSQLMock(t)
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta("INSERT INTO public.agent_favorites (agent_id, user_id) VALUES ($1, $2) ON CONFLICT (user_id, agent_id) DO NOTHING")).
		WithArgs("agent-1", "user-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM "agent_favorites" WHERE agent_id = $1`)).
		WithArgs("agent-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectExec(`UPDATE "agents" SET "favorite_count"=\$1 WHERE id = \$2`).
		WithArgs(int64(3), "agent-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	count, err := setAgentFavoriteRow(db, "user-1", "agent-1", true)
	if err != nil || count != 3 {
		t.Fatalf("count = %d, err = %v", count, err)
	}
}
