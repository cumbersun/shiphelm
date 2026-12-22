package lifecycle

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

// The desktop reads this private file instead of inventing a new secret whenever
// a window starts. Web pages never receive the desktop bridge credential.
func SharedSecret(dir, configured string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "bridge-token")
	if configured == "" {
		if data, err := os.ReadFile(path); err == nil {
			configured = strings.TrimSpace(string(data))
		}
	}
	if configured == "" {
		b := make([]byte, 32)
		if _, err := rand.Read(b); err != nil {
			return "", err
		}
		configured = hex.EncodeToString(b)
	}
	if err := os.WriteFile(path, []byte(configured), 0600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return "", err
	}
	return configured, nil
}
