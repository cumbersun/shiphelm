package model

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestBugReadSearchSQLDoesNotLogQueryText(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var output bytes.Buffer
	logx.SetWriter(logx.NewWriter(&output))
	defer logx.Reset()
	mock.ExpectQuery(`select b.status .*group by`).WithArgs("%private-query%").WillReturnRows(sqlmock.NewRows([]string{"status", "severity", "count"}).AddRow("new", "major", 1))
	m := NewBugsModel(sqlx.NewSqlConnFromDB(db))
	rows, err := m.CountGrouped(ctxkey.WithAgentBugReadAll(context.Background()), BugsFilter{Keyword: "private-query"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("query changed: %v", err)
	}
	if strings.Contains(output.String(), "private-query") {
		t.Fatal("query text leaked to SQL logs")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
