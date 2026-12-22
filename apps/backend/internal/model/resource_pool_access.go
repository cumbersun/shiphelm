package model

import "strings"

// HasResourcePoolAccess allows users with the effective PMO/HR role or an
// explicitly configured local users.id allowlist entry.
func HasResourcePoolAccess(userID string, roleAllowed bool, allowedUserIDs []string) bool {
	if roleAllowed {
		return true
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return false
	}
	for _, allowedID := range allowedUserIDs {
		allowedID = strings.TrimSpace(allowedID)
		if allowedID != "" && strings.EqualFold(allowedID, userID) {
			return true
		}
	}
	return false
}
