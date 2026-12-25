/**
 * @file apps/backend/internal/gatewaydevice/repository.go
 * @module backend/gateway-device
 * @description PostgreSQL Gateway 设备仓储；绑定原子撤销旧设备，认证仅比较 device token SHA-256。
 * @owner Snow-Web3-BE
 */
package gatewaydevice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type SQLRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) *SQLRepository {
	if db == nil {
		return nil
	}
	return &SQLRepository{db: db}
}

func (r *SQLRepository) Bind(ctx context.Context, userID string, input BindInput, tokenHash []byte) (device Device, err error) {
	err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Serialize all first/re-bind operations for this account, including empty rows.
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtextextended(?, 0))`, userID).Error; err != nil {
			return err
		}
		now := time.Now().UTC()
		if input.PreviousDeviceToken != "" {
			previousHash := sha256.Sum256([]byte(input.PreviousDeviceToken))
			var previous struct{ ID string }
			if err := tx.Raw(`SELECT id FROM local_gateway_devices WHERE user_id=? AND device_token_hash=? FOR UPDATE`, userID, previousHash[:]).Scan(&previous).Error; err != nil {
				return err
			}
			if previous.ID != "" {
				if err := tx.Exec(`UPDATE local_gateway_devices SET revoked_at=?,updated_at=? WHERE user_id=? AND id<>? AND revoked_at IS NULL`, now, now, userID, previous.ID).Error; err != nil {
					return err
				}
				// Keep every conversation/workspace/provider-home reference stable.
				// Clear presence to fence the old connection until the Gateway restarts.
				device = Device{ID: previous.ID, UserID: userID, DeviceName: input.DeviceName, Platform: input.Platform, Arch: input.Arch}
				return tx.Exec(`UPDATE local_gateway_devices SET device_token_hash=?,device_name=?,platform=?,arch=?,bound_at=?,updated_at=?,revoked_at=NULL,last_seen_at=NULL,last_boot_id=NULL,last_connection_id=NULL WHERE id=?`, tokenHash, input.DeviceName, input.Platform, input.Arch, now, now, previous.ID).Error
			}
			return ErrRebindProofInvalid
		}
		if err := tx.Exec(`UPDATE local_gateway_devices SET revoked_at=?, updated_at=? WHERE user_id=? AND revoked_at IS NULL`, now, now, userID).Error; err != nil {
			return err
		}
		device = Device{ID: uuid.NewString(), UserID: userID, DeviceName: input.DeviceName, Platform: input.Platform, Arch: input.Arch}
		if device.DeviceName == "" {
			device.DeviceName = "My Device"
		}
		return tx.Exec(`INSERT INTO local_gateway_devices (id,user_id,device_name,platform,arch,device_token_hash,bound_at,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?)`, device.ID, userID, device.DeviceName, input.Platform, input.Arch, tokenHash, now, now, now).Error
	})
	return device, err
}

func (r *SQLRepository) Authenticate(ctx context.Context, token string) (Device, error) {
	hash := sha256.Sum256([]byte(token))
	var row struct {
		ID, UserID, DeviceName, Platform, Arch string
		GatewayVersion                         *string
		ProtocolVersion                        *int
		Capabilities                           json.RawMessage
		LastSeenAt                             *time.Time
		LastBootID, LastConnectionID           *string
	}
	err := r.db.WithContext(ctx).Raw(`SELECT id,user_id,device_name,platform,arch,gateway_version,protocol_version,capabilities,last_seen_at,last_boot_id,last_connection_id FROM local_gateway_devices WHERE device_token_hash=? AND revoked_at IS NULL`, hash[:]).Scan(&row).Error
	if err != nil || row.ID == "" {
		return Device{}, errors.New("invalid gateway device token")
	}
	device := Device{ID: row.ID, UserID: row.UserID, DeviceName: row.DeviceName, Platform: row.Platform, Arch: row.Arch, LastSeenAt: row.LastSeenAt, LastBootID: row.LastBootID, ConnectionID: row.LastConnectionID}
	if row.GatewayVersion != nil {
		device.Version = *row.GatewayVersion
	}
	if row.ProtocolVersion != nil {
		device.Protocol = *row.ProtocolVersion
	}
	_ = json.Unmarshal(row.Capabilities, &device.Capabilities)
	return device, nil
}

func (r *SQLRepository) Status(ctx context.Context, userID string) (Status, error) {
	var row struct {
		ID, GatewayVersion string
		BindingRevision    string
		Capabilities       json.RawMessage
		ProviderCaps       json.RawMessage `gorm:"column:provider_capabilities"`
		LastSeenAt         *time.Time
	}
	err := r.db.WithContext(ctx).Raw(`SELECT id,COALESCE(gateway_version,'') gateway_version,capabilities,provider_capabilities,last_seen_at,bound_at::text binding_revision FROM local_gateway_devices WHERE user_id=? AND revoked_at IS NULL ORDER BY bound_at DESC LIMIT 1`, userID).Scan(&row).Error
	if err != nil {
		return Status{}, err
	}
	status := Status{GatewayID: row.ID, Version: row.GatewayVersion, LastSeenAt: row.LastSeenAt, BindingRevision: row.BindingRevision, ProviderCapabilities: []any{}}
	var capabilities []string
	_ = json.Unmarshal(row.Capabilities, &capabilities)
	for _, capability := range capabilities {
		if capability == "provider_setup_v1" {
			status.SupportsProviderSetupV1 = true
		}
		if capability == "conversation_permissions_v1" {
			status.SupportsPermissions = true
		}
		if capability == "codex_auto_review_v1" {
			status.SupportsAutoReview = true
		}
		if capability == "conversation_ws_v1" {
			status.SupportsConversationWSV1 = true
		}
	}
	if len(row.ProviderCaps) > 0 {
		_ = json.Unmarshal(row.ProviderCaps, &status.ProviderCapabilities)
	}
	status.Online = row.LastSeenAt != nil && time.Since(*row.LastSeenAt) < 60*time.Second
	status.UpgradeRequired = row.ID != "" && !status.SupportsConversationWSV1
	return status, nil
}

func (r *SQLRepository) ListByUser(ctx context.Context, userID string) ([]DeviceSummary, error) {
	var rows []struct {
		ID         string
		DeviceName string
		Platform   string
		Arch       string
		Version    string
		BoundAt    time.Time
		LastSeenAt *time.Time
		RevokedAt  *time.Time
	}
	err := r.db.WithContext(ctx).Raw(`SELECT id,device_name,platform,arch,COALESCE(gateway_version,'') version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE user_id=? ORDER BY (revoked_at IS NOT NULL) ASC, bound_at DESC`, userID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	items := make([]DeviceSummary, 0, len(rows))
	for _, row := range rows {
		revoked := row.RevokedAt != nil
		items = append(items, DeviceSummary{
			GatewayID:  row.ID,
			DeviceName: row.DeviceName,
			Platform:   row.Platform,
			Arch:       row.Arch,
			Version:    row.Version,
			Online:     !revoked && row.LastSeenAt != nil && time.Since(*row.LastSeenAt) < 60*time.Second,
			Revoked:    revoked,
			BoundAt:    row.BoundAt,
			LastSeenAt: row.LastSeenAt,
			RevokedAt:  row.RevokedAt,
		})
	}
	return items, nil
}

func (r *SQLRepository) Revoke(ctx context.Context, userID, deviceID string) (DeviceSummary, error) {
	now := time.Now().UTC()
	var revoked DeviceSummary
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row struct {
			ID         string
			UserID     string
			DeviceName string
			Platform   string
			Arch       string
			Version    string
			BoundAt    time.Time
			LastSeenAt *time.Time
			RevokedAt  *time.Time
		}
		if err := tx.Raw(`SELECT id,user_id,device_name,platform,arch,COALESCE(gateway_version,'') version,bound_at,last_seen_at,revoked_at FROM local_gateway_devices WHERE id=? FOR UPDATE`, deviceID).Scan(&row).Error; err != nil {
			return err
		}
		if row.ID == "" {
			return ErrDeviceNotFound
		}
		if row.UserID != userID {
			return ErrDeviceForbidden
		}
		revokedAt := now
		if row.RevokedAt != nil {
			revokedAt = *row.RevokedAt
		} else {
			res := tx.Exec(`UPDATE local_gateway_devices SET revoked_at=?,last_seen_at=NULL,last_boot_id=NULL,last_connection_id=NULL,updated_at=? WHERE id=? AND user_id=? AND revoked_at IS NULL`, now, now, deviceID, userID)
			if res.Error != nil {
				return res.Error
			}
		}
		revoked = DeviceSummary{
			GatewayID:  row.ID,
			DeviceName: row.DeviceName,
			Platform:   row.Platform,
			Arch:       row.Arch,
			Version:    row.Version,
			Online:     false,
			Revoked:    true,
			BoundAt:    row.BoundAt,
			LastSeenAt: nil,
			RevokedAt:  &revokedAt,
		}
		return nil
	})
	return revoked, err
}
