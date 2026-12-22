package middleware

import "strings"

// Private management commands have their own restricted domain receipts. Never
// copy their bodies or responses to generic audit/request-event projections.
func isPrivateAcceptanceManagementPath(path string) bool {
	return path == "/api/product-acceptance-review" || strings.HasPrefix(path, "/api/product-acceptance-review/")
}

// Validator dependency errors occur before domain handlers can redact them.
// Keep this boundary confined to Mission and acceptance APIs; it grants no
// route access and does not change existing errors on unrelated resources.
func isAcceptancePermissionErrorPath(path string) bool {
	if isPrivateAcceptanceManagementPath(path) || path == "/api/missions" || strings.HasPrefix(path, "/api/missions/") || strings.HasPrefix(path, "/api/agent/missions/") {
		return true
	}
	parts := strings.Split(path, "/")
	return len(parts) >= 5 && parts[0] == "" && parts[1] == "api" && parts[2] == "requirements" && parts[3] != "" && (parts[4] == "acceptance-review-context" || parts[4] == "acceptance-snapshots")
}
