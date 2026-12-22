package repo

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBoardTaskTypeQueryContract(t *testing.T) {
	for _, entry := range []string{"all", "column", "siblings"} {
		t.Run(entry, func(t *testing.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			// Match the real generated projection as well as exercising GORM's scan.
			mock.ExpectQuery(`(?s)` + regexp.QuoteMeta("COALESCE(wi.task_kind, '') AS task_kind,") + `\s*` + regexp.QuoteMeta("COALESCE(wi.task_sub_type, '') AS task_sub_type,")).
				WillReturnRows(sqlmock.NewRows([]string{"id", "task_kind", "task_sub_type", "total_count"}).AddRow("task-1", "operation", "release", 1))
			r := &workbenchBoardRepository{db: db}
			var rows []WorkbenchBoardRow
			switch entry {
			case "all":
				rows, err = r.FindBoardItems(context.Background(), "user", time.Now())
			case "column":
				rows, _, err = r.FindBoardColumnItems(context.Background(), "user", time.Now(), "pending", nil, 30)
			case "siblings":
				rows, err = r.FindBoardRequirementItems(context.Background(), "user", time.Now(), "pending", []string{"req-1"})
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) != 1 {
				t.Fatalf("rows=%d", len(rows))
			}
			if rows[0].TaskKind != "operation" || rows[0].TaskSubType != "release" {
				t.Fatalf("type fields lost in scan: %+v", rows[0])
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
