package repo

import (
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestWorkbenchBoardEpochMatchesCursorAcrossDatabaseTimezones(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("WORKBENCH_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("WORKBENCH_POSTGRES_TEST_DSN is not set")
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
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	if err := tx.Exec("SET LOCAL TIME ZONE 'Asia/Shanghai'").Error; err != nil {
		t.Fatal(err)
	}

	var followsCursor bool
	if err := tx.Raw(`
		SELECT ROW(TIMESTAMPTZ '1970-01-01 00:00:00+00', 'work-31'::text)
		     > ROW(?::timestamptz, 'work-30'::text) AS follows_cursor
	`, time.Unix(0, 0).UTC()).Scan(&followsCursor).Error; err != nil {
		t.Fatal(err)
	}
	if !followsCursor {
		t.Fatal("UTC epoch row must remain after the cursor in an Asia/Shanghai database session")
	}
}
