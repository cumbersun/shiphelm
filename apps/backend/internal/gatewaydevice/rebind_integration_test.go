package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/localconversation"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestRebindPreservesConversationAndRotatesCredential(t *testing.T) {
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
	schema := "rebind_" + uuid.NewString()[:8]
	if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_local_cli_conversation_v1.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(string(migration)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := NewRepository(db)
	owner := uuid.NewString()
	oldHash := sha256.Sum256([]byte("old-token"))
	newHash := sha256.Sum256([]byte("new-token"))
	original, err := repo.Bind(ctx, owner, BindInput{DeviceName: "Mac", Platform: "darwin", Arch: "arm64"}, oldHash[:])
	if err != nil {
		t.Fatal(err)
	}
	conversation := uuid.NewString()
	if err := db.Exec(`INSERT INTO local_conversations(id,user_id,gateway_id,title,provider,current_provider_session_id,workspace_ref) VALUES (?,?,?,'retained','codex','session-kept','workspace-kept')`, conversation, owner, original.ID).Error; err != nil {
		t.Fatal(err)
	}
	var input BindInput
	if err := json.Unmarshal([]byte(`{"device_name":"Renamed Mac","platform":"darwin","arch":"arm64","previous_device_token":"old-token"}`), &input); err != nil {
		t.Fatal(err)
	}
	rebound, err := repo.Bind(ctx, owner, input, newHash[:])
	if err != nil {
		t.Fatal(err)
	}
	if rebound.ID != original.ID {
		t.Fatal("same local credentials produced a new Gateway ID; old conversation is stranded")
	}
	if _, err := repo.Authenticate(ctx, "old-token"); err == nil {
		t.Fatal("old token still accepted")
	}
	if device, err := repo.Authenticate(ctx, "new-token"); err != nil || device.ID != original.ID {
		t.Fatal("new token cannot authenticate retained device")
	}
	// Simulate new Gateway heartbeat/capability reporting; send through the real repository.
	if err := db.Exec(`UPDATE local_gateway_devices SET last_seen_at=now(),capabilities='["conversation_ws_v1"]',provider_capabilities='[{"provider":"codex","available":true}]' WHERE id=?`, original.ID).Error; err != nil {
		t.Fatal(err)
	}
	_, run, err := localconversation.NewRepository(db).CreateMessageRun(ctx, localconversation.CreateMessageRunInput{ConversationID: conversation, UserID: owner, Content: "continue", ClientRequestID: uuid.NewString()})
	if err != nil || run.GatewayID == nil || *run.GatewayID != original.ID {
		t.Fatalf("old conversation cannot continue: %v", err)
	}
	var saved struct{ CurrentProviderSessionID, WorkspaceRef string }
	if err := db.Raw(`SELECT current_provider_session_id,workspace_ref FROM local_conversations WHERE id=?`, conversation).Scan(&saved).Error; err != nil {
		t.Fatal(err)
	}
	if saved.CurrentProviderSessionID != "session-kept" || saved.WorkspaceRef != "workspace-kept" {
		t.Fatal("resume context changed")
	}
	// A different account or a stale/invalid proof must not inherit the identity.
	input.PreviousDeviceToken = "new-token"
	if _, err := repo.Bind(ctx, uuid.NewString(), input, []byte("another-hash")); !errors.Is(err, ErrRebindProofInvalid) {
		t.Fatal("cross-account proof accepted")
	}
	input.PreviousDeviceToken = "old-token"
	if _, err := repo.Bind(ctx, owner, input, []byte("replacement-hash")); !errors.Is(err, ErrRebindProofInvalid) {
		t.Fatal("stale proof replaced valid device")
	}
	// No proof means a different installation; same display name is not identity.
	replacement, err := repo.Bind(ctx, owner, BindInput{DeviceName: "Renamed Mac", Platform: "darwin", Arch: "arm64"}, []byte("replacement-hash"))
	if err != nil {
		t.Fatal(err)
	}
	if replacement.ID == original.ID {
		t.Fatal("computer name reused identity without proof")
	}
	input.PreviousDeviceToken = "new-token"
	returned, err := repo.Bind(ctx, owner, input, []byte("returned-hash"))
	if err != nil || returned.ID != original.ID {
		t.Fatalf("original machine could not rebind after another device: %v", err)
	}
}
