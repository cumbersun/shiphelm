/**
 * @file apps/local-gateway/internal/conversation/device/keychain.go
 * @module local-gateway/conversation/device
 * @description 长期 Gateway device token 的 macOS Keychain 存取；凭证不进入配置文件或 SQLite。
 * @owner Snow-Web3-BE
 */
package device

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

const keychainService = "Gate Codriver Local Gateway"

var ErrCredentialsNotFound = errors.New("gateway device credentials not found")

type Credentials struct {
	BackendURL  string `json:"backend_url,omitempty"`
	UserID      string `json:"user_id"`
	GatewayID   string `json:"gateway_id"`
	DeviceToken string `json:"device_token"`
}

type CredentialStore interface {
	Save(context.Context, Credentials) error
	Load(context.Context) (Credentials, error)
}

type MacKeychain struct {
	BackendURL string
	// Test seam for the operating-system boundary; never log command arguments.
	run func(context.Context, ...string) ([]byte, error)
}

func (k MacKeychain) command(ctx context.Context, args ...string) ([]byte, error) {
	if k.run != nil {
		return k.run(ctx, args...)
	}
	return exec.CommandContext(ctx, "/usr/bin/security", args...).Output()
}

func (k MacKeychain) account() (string, error) {
	endpoint, err := bindURL(k.BackendURL)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("device-v2-%x", sha256.Sum256([]byte(endpoint))), nil
}

func (k MacKeychain) Save(ctx context.Context, credentials Credentials) error {
	account, err := k.account()
	if err != nil {
		return err
	}
	endpoint, err := bindURL(credentials.BackendURL)
	expected, _ := bindURL(k.BackendURL)
	if err != nil || endpoint != expected || credentials.GatewayID == "" || credentials.DeviceToken == "" {
		return errors.New("Gateway 凭据与目标环境不匹配，未保存")
	}
	data, err := json.Marshal(credentials)
	if err != nil {
		return err
	}
	_, err = k.command(ctx, "add-generic-password", "-U", "-s", keychainService, "-a", account, "-w", string(data))
	if err != nil {
		return errors.New("无法保存 Gateway 环境凭据，请检查 Keychain 权限")
	}
	return nil
}

func (k MacKeychain) Load(ctx context.Context) (Credentials, error) {
	account, err := k.account()
	if err != nil {
		return Credentials{}, err
	}
	credentials, err := k.loadAccount(ctx, account)
	legacy := false
	if errors.Is(err, ErrCredentialsNotFound) {
		legacy = true
		credentials, err = k.loadAccount(ctx, "device")
	}
	if err != nil {
		return Credentials{}, err
	}
	if credentials.BackendURL == "" {
		return Credentials{}, errors.New("旧 Gateway 凭据缺少环境标记，无法安全识别原设备；请先核实恢复，未新建绑定")
	}
	endpoint, err := bindURL(credentials.BackendURL)
	expected, _ := bindURL(k.BackendURL)
	if err != nil {
		return Credentials{}, errors.New("Gateway 凭据环境标记无效")
	}
	if endpoint != expected {
		if legacy {
			return Credentials{}, ErrCredentialsNotFound
		}
		return Credentials{}, errors.New("Gateway 环境凭据不匹配，未使用或覆盖")
	}
	return credentials, nil
}

func (k MacKeychain) loadAccount(ctx context.Context, account string) (Credentials, error) {
	out, err := k.command(ctx, "find-generic-password", "-s", keychainService, "-a", account, "-w")
	if err != nil {
		return Credentials{}, keychainReadError(err)
	}
	var credentials Credentials
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(out))), &credentials); err != nil {
		return Credentials{}, err
	}
	if credentials.GatewayID == "" || credentials.DeviceToken == "" {
		return Credentials{}, errors.New("Gateway 凭据不完整，未新建绑定")
	}
	return credentials, nil
}

func keychainReadError(err error) error {
	if errors.Is(err, ErrCredentialsNotFound) {
		return ErrCredentialsNotFound
	}
	var exit *exec.ExitError
	// errSecItemNotFound (-25300) is exit 44 from the security CLI.
	// Locked/denied/unavailable Keychain must not trigger a fresh device binding.
	if errors.As(err, &exit) && exit.ExitCode() == 44 {
		return ErrCredentialsNotFound
	}
	return errors.New("cannot read Gateway credentials from Keychain")
}
