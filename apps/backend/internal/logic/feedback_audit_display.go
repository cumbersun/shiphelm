package logic

import (
	"encoding/json"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
)

// Filter before both JSON assembly and audit-rule display mapping. The stored
// receipt remains unchanged for retry handling and never becomes UI data.
func feedbackAuditForDisplay(log *model.AuditLogs) *model.AuditLogs {
	if log == nil || !strings.EqualFold(log.ResourceType, "FEEDBACK") {
		return log
	}
	public := *log
	var context map[string]any
	_ = json.Unmarshal([]byte(log.Context), &context)
	visible := make(map[string]any)
	for _, key := range []string{"operationId", "spaceId", "versionBefore", "versionAfter", "changes"} {
		if value, ok := context[key]; ok {
			visible[key] = value
		}
	}
	if receipt, ok := context["receipt"].(map[string]any); ok {
		if id, ok := receipt["submissionId"].(string); ok && id != "" {
			visible["submissionId"] = id
		}
	}
	encoded, _ := json.Marshal(visible)
	public.Context = string(encoded)
	return &public
}
