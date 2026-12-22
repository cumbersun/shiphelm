package helpers

import (
	"gateai_aicp/apps/event-consumer/internal/builder"
)

// UserRef is a lightweight user entry for payload members arrays.
type UserRef struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	RoleKey     string `json:"role_key,omitempty"`
}

// ResolveUserNames batch-resolves user IDs to display names.
// Delegates to BuilderContext's method which holds the userNameCache.
func ResolveUserNames(bctx *builder.BuilderContext, userIDs []string) map[string]string {
	return bctx.ResolveUserNames(userIDs)
}
