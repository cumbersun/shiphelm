package logic

import (
	"reflect"
	"strings"
)

// Match the requirement timeline's distinction between business milestones and
// full audit data. This projection is read-only and also applies to old events.
func filterFeedbackTimelineDetail(eventType string, detail *ActivityEventDetailInput) (*ActivityEventDetailInput, bool) {
	if detail == nil {
		return nil, eventType != "feedback_save"
	}
	clean := *detail
	clean.Changes = nil
	clean.Sentence = nil
	if eventType == "feedback_create" {
		return &clean, true
	}
	for _, change := range detail.Changes {
		switch change.Field {
		case "title", "description", "attributes", "userInfo", "attachments", "businessId":
			continue
		case "participants":
			before, oldOK := feedbackActivityParticipants(change.OldValue)
			after, newOK := feedbackActivityParticipants(change.NewValue)
			if !oldOK || !newOK || len(feedbackChangedParticipantRoles(before, after)) == 0 {
				continue
			}
		case "nodeData":
			before := feedbackTimelineDecisions(change.OldValue)
			after := feedbackTimelineDecisions(change.NewValue)
			if reflect.DeepEqual(before, after) {
				continue
			}
			change.OldValue, change.NewValue = before, after
			change.OldDisplay, change.NewDisplay = nil, nil
		default:
			if reflect.DeepEqual(change.OldValue, change.NewValue) {
				continue
			}
		}
		clean.Changes = append(clean.Changes, change)
	}
	action := strings.TrimPrefix(eventType, "feedback_")
	for i, change := range clean.Changes {
		before, _ := change.OldValue.(string)
		after, _ := change.NewValue.(string)
		if change.Field == "stage" && isFeedbackTransitionStagePair(action, before, after) {
			copy(clean.Changes[1:i+1], clean.Changes[:i])
			clean.Changes[0] = change
			break
		}
	}
	return &clean, eventType != "feedback_save" || len(clean.Changes) > 0
}

func feedbackTimelineDecisions(raw any) map[string]any {
	value, _ := feedbackActivityJSONObject(raw)
	result := map[string]any{}
	for _, module := range []string{"suggestionEvaluation", "issueEvaluation"} {
		fields, _ := value[module].(map[string]any)
		selected := map[string]any{}
		for _, key := range []string{"conclusion", "engineeringConclusion", "suggestionType", "issueType", "priority", "complexity"} {
			if v, ok := fields[key]; ok {
				selected[key] = v
			}
		}
		if len(selected) > 0 {
			result[module] = selected
		}
	}
	return result
}

func feedbackChangedParticipantRoles(before, after []FeedbackParticipantInput) map[string]bool {
	group := func(people []FeedbackParticipantInput) map[string]map[string]bool {
		roles := map[string]map[string]bool{}
		for _, person := range people {
			if strings.EqualFold(person.RoleCode, "WATCHER") {
				continue
			}
			if roles[person.RoleCode] == nil {
				roles[person.RoleCode] = map[string]bool{}
			}
			roles[person.RoleCode][person.UserID] = true
		}
		return roles
	}
	oldRoles, newRoles := group(before), group(after)
	changed := map[string]bool{}
	for role, members := range oldRoles {
		if !reflect.DeepEqual(members, newRoles[role]) {
			changed[role] = true
		}
	}
	for role, members := range newRoles {
		if !reflect.DeepEqual(members, oldRoles[role]) {
			changed[role] = true
		}
	}
	return changed
}
