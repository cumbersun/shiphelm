package webhook

import (
	"os"
	"strings"
)

func ResolveSecret(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "env:") {
		return strings.TrimSpace(os.Getenv(strings.TrimSpace(strings.TrimPrefix(ref, "env:"))))
	}
	envKey := "CODRIVE_WEBHOOK_SECRET_" + strings.NewReplacer(":", "_", "-", "_").Replace(strings.ToUpper(ref))
	if secret := strings.TrimSpace(os.Getenv(envKey)); secret != "" {
		return secret
	}
	return ref
}
