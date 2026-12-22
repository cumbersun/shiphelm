package review

import (
	"encoding/json"
	"strings"
)

// CompletionNotificationRulesForTagCodes selects completion notification targets
// from the requirement tags frozen by the completion transaction.
func CompletionNotificationRulesForTagCodes(requirement CompletionRequirement, tagCodes []string, configs []CompletionNotificationRuleConfig) ([]CompletionNotificationRule, bool) {
	if len(tagCodes) == 0 || len(configs) == 0 || ValidateCompletionNotificationRuleConfigs(configs) != nil {
		return nil, false
	}

	tagSet := make(map[string]struct{}, len(tagCodes))
	forms := make([]string, 0, len(tagCodes))
	for _, code := range tagCodes {
		code = strings.TrimSpace(code)
		if code == "" {
			continue
		}
		tagSet[code] = struct{}{}
		switch code {
		case CollaborationTagTSGroup:
			forms = append(forms, CollaborationValueGroupMessage)
		case CollaborationTagTSAnnouncement:
			forms = append(forms, CollaborationValueAnnouncement)
		case CollaborationTagTSHelpCenter:
			forms = append(forms, CollaborationValueHelpCenterDoc)
		case CollaborationTagTSSpecialTraining:
			forms = append(forms, CollaborationValueSpecialTraining)
		}
	}

	result := make([]CompletionNotificationRule, 0, len(configs))
	for _, config := range configs {
		if !config.Enabled {
			continue
		}
		matched := false
		for _, code := range config.TagCodes {
			if _, ok := tagSet[strings.TrimSpace(code)]; ok {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		payload, err := json.Marshal(CompletionNotificationPayload{
			Requirement:         requirement,
			RuleCode:            config.RuleCode,
			TSNotificationForms: append([]string(nil), forms...),
		})
		if err != nil {
			continue
		}
		result = append(result, CompletionNotificationRule{
			RuleCode:        config.RuleCode,
			TargetConfigKey: config.ChatID,
			Payload:         payload,
		})
	}
	return result, len(result) > 0
}
