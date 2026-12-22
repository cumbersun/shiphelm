package handler

import (
	"os"
	"path/filepath"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestMetricsUsageMigrationPostgres(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("set METRICS_TEST_DSN for PostgreSQL integration tests")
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
	if err := tx.Exec(`create temp table request_events (
		id bigint, completed_at timestamptz, status text, status_code int, method text
	)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Exec(`insert into request_events values (1, now(), 'completed', 200, 'POST')`).Error; err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "..", "..", "event-consumer", "migrations", "005_request_event_user_metrics.sql")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := tx.Exec(string(source)).Error; err != nil {
			t.Fatalf("migration run %d: %v", i+1, err)
		}
	}
	var old struct {
		ID       int64
		UserID   *string
		Username *string
	}
	if err := tx.Raw(`select id, user_id::text, username from request_events where id = 1`).Scan(&old).Error; err != nil {
		t.Fatal(err)
	}
	if old.ID != 1 || old.UserID != nil || old.Username != nil {
		t.Fatalf("migration must preserve anonymous historical events: %+v", old)
	}
	if err := tx.Exec(`insert into request_events (id,completed_at,status,status_code,method,user_id,username)
		values (2,now(),'completed',200,'POST','00000000-0000-0000-0000-000000000001','metrics tester')`).Error; err != nil {
		t.Fatal(err)
	}
	var indexCount int64
	if err := tx.Raw(`select count(*) from pg_index i join pg_class c on c.oid = i.indexrelid
		where i.indrelid = 'request_events'::regclass and c.relname = 'idx_request_events_user_metrics'
		and i.indpred is not null`).Scan(&indexCount).Error; err != nil {
		t.Fatal(err)
	}
	if indexCount != 1 {
		t.Fatalf("expected one partial activity index, got %d", indexCount)
	}
}
