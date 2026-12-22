package logic

import (
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercise the same SQL pagination boundary as Search against real, isolated PostgreSQL.
func TestScheduleSearchIncludesTasksBeyondFirstPage(t *testing.T) {
	dsn := os.Getenv("QUERY_VIEWS_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	tx := db.Begin()
	defer tx.Rollback()
	if err := tx.Exec(`CREATE TEMP TABLE schedule_pagination_tasks AS SELECT n AS id, CASE WHEN n <= 1000 THEN 'completed' ELSE 'in_progress' END AS status FROM generate_series(1, 1002) AS n`).Error; err != nil {
		t.Fatal(err)
	}
	for _, entity := range []string{"schedule", "work_item"} {
		t.Run(entity, func(t *testing.T) {
			for _, completed := range []bool{true, false} {
				query := tx.Table("schedule_pagination_tasks").Order("id")
				if !completed {
					query = query.Where("status <> ?", "completed")
				}
				var rows []struct {
					ID     int
					Status string
				}
				if err := applyQuerySearchPagination(query, entity, 0, 1000).Scan(&rows).Error; err != nil {
					t.Fatal(err)
				}
				want := 2
				if completed {
					want = 1002
					if entity == "work_item" {
						want = 1000
					}
				}
				if len(rows) != want {
					t.Fatalf("includeCompleted=%v: got %d rows, want %d", completed, len(rows), want)
				}
				if entity == "schedule" && rows[len(rows)-1].ID != 1002 {
					t.Fatal("unfinished task disappeared")
				}
			}
		})
	}
	var rows []struct{ ID int }
	if err := applyQuerySearchPagination(tx.Table("schedule_pagination_tasks").Order("id"), "work_item", 1000, 1000).Scan(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != 1001 {
		t.Fatalf("ordinary page 2: %+v", rows)
	}
}
