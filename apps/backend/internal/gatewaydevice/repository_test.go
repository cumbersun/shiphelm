package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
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

func TestRepositoryListByUserAndRevokeOwnership(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	repo := NewRepository(db)
	now := time.Now().UTC()
	revokedAt := now.Add(-time.Hour)

	mock.ExpectQuery(`SELECT id,device_name,platform,arch,COALESCE\(gateway_version,''\) version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE user_id=\$1 ORDER BY`).
		WithArgs("owner-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "device_name", "platform", "arch", "version", "bound_at", "last_seen_at", "revoked_at"}).
			AddRow("gw-linux", "Linux Box", "linux", "amd64", "v1.0.0", now, now, nil).
			AddRow("gw-win", "Win Box", "windows", "amd64", "v1.0.0", now.Add(-2*time.Hour), nil, &revokedAt))

	items, err := repo.ListByUser(context.Background(), "owner-1")
	if err != nil || len(items) != 2 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	if !items[0].Online || items[0].Revoked || items[0].Platform != "linux" {
		t.Fatalf("unexpected active device: %+v", items[0])
	}
	if items[1].Online || !items[1].Revoked || items[1].Platform != "windows" {
		t.Fatalf("unexpected revoked device: %+v", items[1])
	}

	// Cross-user revoke must fail with ErrDeviceForbidden and not issue UPDATE.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id,user_id,device_name,platform,arch,COALESCE\(gateway_version,''\) version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE id=\$1 FOR UPDATE`).
		WithArgs("gw-linux").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "device_name", "platform", "arch", "version", "bound_at", "last_seen_at", "revoked_at"}).
			AddRow("gw-linux", "owner-1", "Linux Box", "linux", "amd64", "v1.0.0", now, now, nil))
	mock.ExpectRollback()
	if _, err := repo.Revoke(context.Background(), "attacker-2", "gw-linux"); !errors.Is(err, ErrDeviceForbidden) {
		t.Fatalf("expected ErrDeviceForbidden, got %v", err)
	}

	// Missing device returns ErrDeviceNotFound.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id,user_id,device_name,platform,arch,COALESCE\(gateway_version,''\) version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE id=\$1 FOR UPDATE`).
		WithArgs("gw-missing").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "device_name", "platform", "arch", "version", "bound_at", "last_seen_at", "revoked_at"}))
	mock.ExpectRollback()
	if _, err := repo.Revoke(context.Background(), "owner-1", "gw-missing"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("expected ErrDeviceNotFound, got %v", err)
	}

	// Owner revoke sets revoked_at and clears presence atomically.
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id,user_id,device_name,platform,arch,COALESCE\(gateway_version,''\) version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE id=\$1 FOR UPDATE`).
		WithArgs("gw-linux").
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_id", "device_name", "platform", "arch", "version", "bound_at", "last_seen_at", "revoked_at"}).
			AddRow("gw-linux", "owner-1", "Linux Box", "linux", "amd64", "v1.0.0", now, now, nil))
	mock.ExpectExec(`UPDATE local_gateway_devices SET revoked_at=\$1,last_seen_at=NULL,last_boot_id=NULL,last_connection_id=NULL,updated_at=\$2 WHERE id=\$3 AND user_id=\$4 AND revoked_at IS NULL`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "gw-linux", "owner-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	revoked, err := repo.Revoke(context.Background(), "owner-1", "gw-linux")
	if err != nil || !revoked.Revoked || revoked.Online || revoked.RevokedAt == nil {
		t.Fatalf("unexpected revoke result: %+v err=%v", revoked, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
