package protocol

import "fmt"

const PermissionCapability = "conversation_permissions_v1"
const AutoReviewCapability = "codex_auto_review_v1"
const CursorAutoReviewCapability = "cursor_auto_review_v1"
const CursorFullAccessCapability = "cursor_full_access_v1"

func NormalizePermissionMode(mode string) (string, error) {
	if mode == "" {
		return "ask", nil
	}
	switch mode {
	case "ask", "auto", "full":
		return mode, nil
	}
	return "", fmt.Errorf("invalid permission mode %q", mode)
}
