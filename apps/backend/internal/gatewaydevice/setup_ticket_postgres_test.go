package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// A dedicated PostgreSQL database is required. Each run owns its temporary
// schema and exercises the real device status query, migration and rebind SQL.
func TestSetupTicketPostgresBindingRevision(t *testing.T) {
	dsn := os.Getenv("LOCAL_CONVERSATION_POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Skip("dedicated PostgreSQL test DSN required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	defer sqlDB.Close()
	schema := "setup_" + uuid.NewString()[:8]
	if err = db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	if err = db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_local_cli_conversation_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewRepository(db)
	owner := uuid.NewString()
	oldHash := sha256.Sum256([]byte("old-setup-proof"))
	device, err := repo.Bind(ctx, owner, BindInput{DeviceName: "Mac", Platform: "darwin", Arch: "arm64"}, oldHash[:])
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`UPDATE local_gateway_devices SET last_seen_at=now(),capabilities='["conversation_ws_v1","provider_setup_v1"]' WHERE id=?`, device.ID).Error; err != nil {
		t.Fatal(err)
	}
	status, err := repo.Status(ctx, owner)
	if err != nil || status.BindingRevision == "" || !status.SupportsProviderSetupV1 {
		t.Fatalf("status query did not expose binding revision: %+v %v", status, err)
	}
	r := miniredis.RunT(t)
	service := NewSetupTicketService(NewRedisSetupTicketStore(redis.MustNewRedis(redis.RedisConf{Host: r.Addr(), Type: "node"}), "postgres"), repo)
	ticket, err := service.Issue(ctx, owner, device.ID, "codex", "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	newHash := sha256.Sum256([]byte("new-setup-proof"))
	if _, err = repo.Bind(ctx, owner, BindInput{PreviousDeviceToken: "old-setup-proof", DeviceName: "Mac", Platform: "darwin", Arch: "arm64"}, newHash[:]); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(`UPDATE local_gateway_devices SET last_seen_at=now(),capabilities='["conversation_ws_v1","provider_setup_v1"]' WHERE id=?`, device.ID).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = service.Consume(ctx, ticket.Ticket, "new-setup-proof", "codex", "https://app.example.com"); !errors.Is(err, ErrSetupTicketInvalid) {
		t.Fatalf("pre-rebind ticket accepted after credential rotation: %v", err)
	}
	ticket, err = service.Issue(ctx, owner, device.ID, "codex", "https://app.example.com")
	if err != nil {
		t.Fatal(err)
	}
	grant, err := service.Consume(ctx, ticket.Ticket, "new-setup-proof", "codex", "https://app.example.com")
	if err != nil || grant.UserID != owner || grant.BindingRevision == status.BindingRevision {
		t.Fatalf("new binding could not exchange scoped ticket: %v", err)
	}
}
