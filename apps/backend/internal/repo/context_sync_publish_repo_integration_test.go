package repo

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestContextSyncPublishRepositoryPreflightIntegration(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("CONTEXT_SYNC_POSTGRES_TEST_DSN"))
	if dsn == "" {
		t.Skip("CONTEXT_SYNC_POSTGRES_TEST_DSN is not set")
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

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := NewContextSyncPublishRepository(db).CheckReady(ctx); err != nil {
		t.Fatal(err)
	}
}
