package device

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gateai_aicp/apps/local-gateway/internal/config"
)

const credentialServiceName = "shiphelm-local-gateway"

// ProtectedCredentialStore extends CredentialStore with scoped deletion.
type ProtectedCredentialStore interface {
	CredentialStore
	Forget(context.Context) error
}

// NewCredentialStore returns the target platform's protected device credential store.
func NewCredentialStore(backendURL string) ProtectedCredentialStore {
	return newPlatformCredentialStore(backendURL)
}

func scopeAccount(backendURL string) (string, error) {
	endpoint, err := bindURL(backendURL)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("device-v2-%x", sha256.Sum256([]byte(endpoint))), nil
}

func validateScopedCredentials(backendURL string, credentials Credentials) error {
	expected, err := bindURL(backendURL)
	if err != nil {
		return err
	}
	if credentials.BackendURL == "" {
		return errors.New("Gateway 凭据缺少环境标记，无法安全识别原设备")
	}
	endpoint, err := bindURL(credentials.BackendURL)
	if err != nil {
		return errors.New("Gateway 凭据环境标记无效")
	}
	if endpoint != expected {
		return errors.New("Gateway 环境凭据不匹配，未使用或覆盖")
	}
	if credentials.GatewayID == "" || credentials.DeviceToken == "" {
		return errors.New("Gateway 凭据不完整，未保存或使用")
	}
	return nil
}

func defaultCredentialsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("无法确定当前用户主目录")
	}
	return filepath.Join(home, config.DefaultDataDirName, "credentials"), nil
}

func zeroBytes(buf []byte) {
	for i := range buf {
		buf[i] = 0
	}
}
