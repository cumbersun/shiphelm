package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	_ "github.com/lib/pq"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestWorkItemsExcludeDeletedRequirementIntegration(t *testing.T) {
	dsn := os.Getenv("REQ5343_TEST_DSN")
	if dsn == "" {
		t.Skip("REQ5343_TEST_DSN not configured")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`CREATE TEMP TABLE requirements (id uuid PRIMARY KEY, deleted_at timestamptz, priority text) ON COMMIT DROP;
 INSERT INTO requirements VALUES ('00000000-0000-0000-0000-000000000001', NULL, 'P1'), ('00000000-0000-0000-0000-000000000002', now(), 'P1')`); err != nil {
		t.Fatal(err)
	}
	var columns []string
	rowType := reflect.TypeOf(WorkItems{})
	for i := 0; i < rowType.NumField(); i++ {
		field := rowType.Field(i)
		sqlType := "text"
		switch field.Type.String() {
		case "string":
			sqlType = "text NOT NULL DEFAULT ''"
		case "time.Time":
			sqlType = "timestamptz NOT NULL DEFAULT now()"
		case "sql.NullTime":
			sqlType = "timestamptz"
		case "sql.NullInt64":
			sqlType = "bigint"
		}
		columns = append(columns, field.Tag.Get("db")+" "+sqlType)
	}
	if _, err := tx.Exec("CREATE TEMP TABLE work_items (" + strings.Join(columns, ",") + ") ON COMMIT DROP"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO work_items(id, requirement_id, work_item_type, created_at) VALUES
 ('live', '00000000-0000-0000-0000-000000000001', 'requirement', '2026-01-02'),
 ('deleted', '00000000-0000-0000-0000-000000000002', 'requirement', '2026-01-01'),
 ('review', '00000000-0000-0000-0000-000000000002', 'review', '2026-01-01'),
 ('bug', '', 'bug', '2026-01-03')`); err != nil {
		t.Fatal(err)
	}
	m := NewWorkItemsModel(sqlx.NewSqlConnFromSession(sqlx.NewSessionFromTx(tx))).(*customWorkItemsModel)
	m.table = `"pg_temp"."work_items"`
	for _, kind := range []string{"", "requirement", "review"} {
		t.Run(fmt.Sprintf("kind_%s", kind), func(t *testing.T) {
			filter := WorkItemsFilter{WorkItemType: kind, SortBy: "created_at", SortOrder: "asc"}
			count, err := m.Count(context.Background(), filter)
			if err != nil {
				t.Fatal(err)
			}
			want := int64(2)
			if kind == "requirement" {
				want = 1
			}
			if kind == "review" {
				want = 0
			}
			if count != want {
				t.Fatalf("count = %d, want %d", count, want)
			}
			for offset := 0; offset <= int(want); offset++ {
				rows, err := m.FindList(context.Background(), filter, offset, 1)
				if err != nil {
					t.Fatal(err)
				}
				if offset == int(want) {
					if len(rows) != 0 {
						t.Fatalf("unexpected last page: %+v", rows)
					}
					continue
				}
				if len(rows) != 1 || (rows[0].Id != "live" && rows[0].Id != "bug") {
					t.Fatalf("invalid page: %+v", rows)
				}
			}
		})
	}
}
