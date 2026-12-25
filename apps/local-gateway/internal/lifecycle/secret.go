package lifecycle

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ErrMissingSharedSecret indicates no local shared secret was configured or persisted.
var ErrMissingSharedSecret = errors.New("SharedSecret 缺失或为空：请通过配置 SharedSecret、环境变量 SHIPHELM_SHARED_SECRET / BRIDGE_SHARED_SECRET 或受保护的 bridge-token 文件显式提供（fail-closed）")

// SharedSecret resolves and persists the local loopback credential (0600).
// Fail-closed: if configured is empty and no non-empty persisted bridge-token exists,
// it returns ErrMissingSharedSecret without auto-generating a bypass secret.
func SharedSecret(dir, configured string) (string, error) {
	path := filepath.Join(dir, "bridge-token")
	secret := strings.TrimSpace(configured)
	if secret == "" {
		if data, err := os.ReadFile(path); err == nil {
			secret = strings.TrimSpace(string(data))
		}
	}
	if secret == "" {
		return "", ErrMissingSharedSecret
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(secret), 0600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return "", err
	}
	return secret, nil
}
