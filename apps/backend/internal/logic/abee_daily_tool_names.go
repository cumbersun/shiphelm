package logic

import "gateai_aicp/apps/backend/internal/pkg/larkabee"

// Historical snapshots and current ISH aliases pass through the same receipt checks.
func canonicalAbeeToolName(value any) string {
	name, _ := value.(string)
	return larkabee.CanonicalCodriveMCPToolName(name)
}
