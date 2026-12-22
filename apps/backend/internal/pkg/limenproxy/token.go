package limenproxy

import (
	"net/http"
	"strings"
)

// ResolveCodriveToken mirrors Abee proxy auth: prefer Limen.DebugToken for local
// fake-login, otherwise the platform session cookie (default aicp_token).
func ResolveCodriveToken(r *http.Request, debugToken, cookieName string) string {
	if debug := strings.TrimSpace(debugToken); debug != "" {
		return debug
	}
	if r == nil {
		return ""
	}
	name := strings.TrimSpace(cookieName)
	if name == "" {
		name = "aicp_token"
	}
	if c, err := r.Cookie(name); err == nil {
		return strings.TrimSpace(c.Value)
	}
	return ""
}
