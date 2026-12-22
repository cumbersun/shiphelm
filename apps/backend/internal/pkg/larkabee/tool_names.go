package larkabee

import "strings"

// CanonicalCodriveMCPToolName accepts the current alias, pinned Limen name and
// original remote name. Other servers retain their separate namespace.
func CanonicalCodriveMCPToolName(name string) string {
	const legacy = "mcp__codriver_agent_mcp__"
	suffix := ""
	switch {
	case strings.HasPrefix(name, legacy+"codrive_"):
		suffix = strings.TrimPrefix(name, legacy)
	case strings.HasPrefix(name, "codrive."):
		suffix = strings.ReplaceAll(name, ".", "_")
	default:
		return name
	}
	for _, r := range suffix {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return name
		}
	}
	return "mcp_" + suffix
}
