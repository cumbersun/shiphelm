package logic

import "gateai_aicp/apps/backend/internal/pkg/larkabee"

func abeeAgentJSONPayload(raw string) string {
	return larkabee.AgentJSONPayload(raw)
}
