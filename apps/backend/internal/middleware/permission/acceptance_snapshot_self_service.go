package permission

import (
	"net/http"
	"strings"
)

// These read-only endpoints authorize the exact published assignment in their
// domain service. They do not grant general requirement/space permissions.
func isAcceptanceSnapshotReadAPI(path, method string) bool {
	if method != http.MethodGet {
		return false
	}
	p := strings.Split(path, "/")
	if len(p) < 5 || p[0] != "" || p[1] != "api" || p[2] != "requirements" || p[3] == "" {
		return false
	}
	if len(p) == 5 {
		return p[4] == "acceptance-review-context" || p[4] == "acceptance-snapshots"
	}
	if p[4] != "acceptance-snapshots" || p[5] == "" {
		return false
	}
	if len(p) == 6 {
		return true
	}
	return len(p) == 9 && p[6] == "attachments" && p[7] != "" && p[8] == "content"
}
