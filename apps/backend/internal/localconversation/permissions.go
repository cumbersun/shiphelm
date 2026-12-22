package localconversation

import (
	"encoding/json"
	"errors"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"gorm.io/gorm"
)

var ErrPermissionGateway = errors.New("请更新并重启 Gateway 和所选工具 CLI 后使用所选权限模式")

func PermissionMode(snapshot json.RawMessage) string {
	var c struct {
		Mode string `json:"execution_permission_mode"`
	}
	_ = json.Unmarshal(snapshot, &c)
	return c.Mode
}
func CheckPermissionGateway(db *gorm.DB, gateway string, snapshot json.RawMessage, provider string) error {
	mode := PermissionMode(snapshot)
	if mode == "" {
		return nil
	}
	if _, err := protocol.NormalizePermissionMode(mode); err != nil {
		return err
	}
	var n int64
	caps := requiredPermissionCapabilities(provider, mode)
	body, _ := json.Marshal(caps)
	if err := db.Raw("SELECT count(*) FROM local_gateway_devices WHERE id=? AND revoked_at IS NULL AND capabilities @> ?::jsonb", gateway, string(body)).Scan(&n).Error; err != nil {
		return err
	}
	if n != 1 {
		return ErrPermissionGateway
	}
	return nil
}

func requiredPermissionCapabilities(provider, mode string) []string {
	caps := []string{protocol.PermissionCapability}
	if provider == "cursor" {
		if mode == "auto" {
			caps = append(caps, protocol.CursorAutoReviewCapability)
		}
		if mode == "full" {
			caps = append(caps, protocol.CursorFullAccessCapability)
		}
	} else if mode == "auto" {
		caps = append(caps, protocol.AutoReviewCapability)
	}
	return caps
}
