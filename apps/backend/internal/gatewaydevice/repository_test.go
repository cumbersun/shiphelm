package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRebindRepositoryKeepsOriginalIDWithProof(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	proof := sha256.Sum256([]byte("original-secret"))
	newHash := sha256.Sum256([]byte("rotated-secret"))
	mock.ExpectBegin()
	mock.ExpectExec(`SELECT pg_advisory_xact_lock`).WithArgs("owner").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT id FROM local_gateway_devices WHERE user_id=\$1 AND device_token_hash=\$2 FOR UPDATE`).WithArgs("owner", proof[:]).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("original-id"))
	mock.ExpectExec(`UPDATE local_gateway_devices SET revoked_at=`).WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "owner", "original-id").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`UPDATE local_gateway_devices SET device_token_hash=`).WithArgs(newHash[:], "Mac", "darwin", "arm64", sqlmock.AnyArg(), sqlmock.AnyArg(), "original-id").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	got, err := NewRepository(db).Bind(context.Background(), "owner", BindInput{PreviousDeviceToken: "original-secret", DeviceName: "Mac", Platform: "darwin", Arch: "arm64"}, newHash[:])
	if err != nil || got.ID != "original-id" {
		t.Fatalf("same device identity lost: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestStatusPreservesProviderCapabilities(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	caps := `[{"provider":"codex","available":true,"models":[{"id":"test-model"}]}]`
	mock.ExpectQuery(`SELECT .*FROM local_gateway_devices WHERE user_id=\$1 AND revoked_at IS NULL`).WithArgs("owner").WillReturnRows(sqlmock.NewRows([]string{"id", "gateway_version", "capabilities", "provider_capabilities", "last_seen_at"}).AddRow("device", "v1", []byte(`["conversation_ws_v1"]`), []byte(caps), time.Now()))
	status, err := NewRepository(db).Status(context.Background(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(status.ProviderCapabilities)
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	_ = json.Unmarshal([]byte(caps), &want)
	_ = json.Unmarshal(encoded, &got)
	wantJSON, _ := json.Marshal(want)
	gotJSON, _ := json.Marshal(got)
	if string(wantJSON) != string(gotJSON) {
		t.Fatalf("provider capabilities lost: %s", encoded)
	}
	if status.GatewayID != "device" || !status.Online || !status.SupportsConversationWSV1 || status.UpgradeRequired {
		t.Fatalf("unexpected status: %+v", status)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
