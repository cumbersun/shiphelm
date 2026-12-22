package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine/enums"
)

func agentRequirementStatusLabel(value string) string {
	return agentEnumDisplayLabel(enums.RequirementStatusOptions, value)
}

func agentBugStatusLabel(value string) string {
	return agentEnumDisplayLabel(enums.BugStatusOptions, value)
}

func agentBugSeverityLabel(value string) string {
	return agentEnumDisplayLabel(enums.BugSeverityOptions, value)
}

func agentBugTypeLabel(value string) string {
	options := append(append([]enums.EnumOption{}, enums.BugTypeOptions...), enums.BugTypeLegacyOptions...)
	return agentEnumDisplayLabel(options, value)
}

func agentEnumDisplayLabel(options []enums.EnumOption, value string) string {
	normalized := strings.TrimSpace(value)
	for _, option := range options {
		if strings.EqualFold(option.Value, normalized) {
			return option.DisplayName
		}
	}
	return ""
}
