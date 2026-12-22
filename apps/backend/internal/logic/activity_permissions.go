package logic

import (
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// Fields that PRD §7 says must stay out of the foreground timeline.
// They may still land in the full audit log.
var activityTimelineDeniedFields = map[string]map[string]struct{}{
	"requirement": {
		"proposer": {}, "proposer_user_id": {}, "actual_proposer": {},
		"business": {}, "business_id": {}, "business_ids": {}, "lead_business_id": {},
		"project": {}, "project_id": {},
		"tags": {}, "watchers": {}, "followers": {},
	},
	"task": {
		"iteration": {}, "iteration_id": {},
		"project": {}, "project_id": {},
		"tags": {},
	},
	"project": {
		"business": {}, "business_id": {}, "business_ids": {}, "lead_business_id": {},
		"project_type": {}, "type": {},
		"tags": {}, "watchers": {}, "followers": {},
	},
	"bug": {
		"watchers": {}, "followers": {},
	},
}

var requirementTimelineDeniedEventTypes = []string{
	"requirement_node_started",
	"requirement_node_skipped",
	"requirement_node_terminated",
	"requirement_task_linked",
	"requirement_bug_linked",
}

var requirementTimelineDeniedEventTypeSet = func() map[string]struct{} {
	denied := make(map[string]struct{}, len(requirementTimelineDeniedEventTypes))
	for _, eventType := range requirementTimelineDeniedEventTypes {
		denied[eventType] = struct{}{}
	}
	return denied
}()

func activityFieldVisibleForTimeline(objectType, field string) bool {
	field = normalizeActivityFieldKey(field)
	if field == "" {
		return true
	}
	if strings.TrimSpace(objectType) == "requirement" && field == "task_schedule" {
		return true
	}
	denied, ok := activityTimelineDeniedFields[strings.TrimSpace(objectType)]
	if !ok {
		return true
	}
	_, hidden := denied[field]
	return !hidden
}

func activityEventVisibleForTimeline(objectType, eventType string) bool {
	objectType = strings.TrimSpace(objectType)
	eventType = strings.TrimSpace(eventType)
	if objectType == "feedback" {
		return eventType != "feedback_attach" && eventType != "feedback_detach" && eventType != "feedback_linked_status_changed"
	}
	if objectType != "requirement" {
		return true
	}
	if _, hidden := requirementTimelineDeniedEventTypeSet[eventType]; hidden {
		return false
	}
	if strings.HasPrefix(eventType, "task_") || strings.HasPrefix(eventType, "bug_") {
		return false
	}
	if strings.HasPrefix(eventType, "requirement_task_") || strings.HasPrefix(eventType, "requirement_bug_") {
		return !activityEventTypeLooksStatusFlow(eventType)
	}
	return true
}

func excludedActivityEventTypesForTimeline(objectType string) []string {
	if strings.TrimSpace(objectType) == "feedback" {
		return []string{"feedback_attach", "feedback_detach", "feedback_linked_status_changed"}
	}
	if strings.TrimSpace(objectType) != "requirement" {
		return nil
	}
	out := make([]string, len(requirementTimelineDeniedEventTypes))
	copy(out, requirementTimelineDeniedEventTypes)
	return out
}

func activityEventTypeLooksStatusFlow(eventType string) bool {
	eventType = strings.TrimSpace(eventType)
	if strings.Contains(eventType, "status") {
		return true
	}
	for _, suffix := range []string{"_started", "_completed", "_reopened", "_skipped", "_terminated", "_resolved", "_closed"} {
		if strings.HasSuffix(eventType, suffix) {
			return true
		}
	}
	return false
}

func normalizeActivityFieldKey(field string) string {
	field = strings.ToLower(strings.TrimSpace(field))
	field = strings.ReplaceAll(field, "-", "_")
	return field
}

func sanitizeActivityDetailForObject(objectType string, detail *ActivityEventDetailInput) (*ActivityEventDetailInput, bool) {
	if detail == nil {
		return nil, true
	}
	clean := &ActivityEventDetailInput{Sentence: detail.Sentence, DetailTarget: cloneActivityDetailTarget(detail.DetailTarget)}
	for _, change := range detail.Changes {
		if !activityFieldVisibleForTimeline(objectType, change.Field) {
			continue
		}
		if change.Visible != nil && !*change.Visible {
			continue
		}
		change.Visible = nil
		clean.Changes = append(clean.Changes, change)
	}
	return clean, len(clean.Changes) > 0 || len(detail.Changes) == 0
}

func applyActivityEventViewerFilter(objectType, eventType string, summary string, detail *ActivityEventDetailInput) (string, *ActivityEventDetailInput, bool) {
	if !activityEventVisibleForTimeline(objectType, eventType) {
		return "", nil, false
	}
	filtered, visible := sanitizeActivityDetailForObject(objectType, detail)
	if strings.TrimSpace(objectType) == "feedback" {
		filtered, visible = filterFeedbackTimelineDetail(eventType, filtered)
		if !visible {
			return "", nil, false
		}
	}
	if detail != nil && len(detail.Changes) > 0 && !visible {
		return "", nil, false
	}
	if filtered != nil {
		filtered.Sentence = nil
	}
	if strings.TrimSpace(summary) == "" || eventType != "project_requirement_added_summary" {
		summary = renderActivitySummaryFromDetail(objectType, eventType, filtered)
	}
	return summary, filtered, true
}

func resolveActivityTimelinePermissions(canView bool) types.ActivityTimelinePermissions {
	return types.ActivityTimelinePermissions{
		CanView:             canView,
		CanComment:          canView,
		CanCreateTopic:      canView,
		CanReply:            canView,
		CanMention:          canView,
		CanViewSystemEvents: canView,
	}
}

func systemEventItemPermissions(canReply bool) types.ActivityItemPermissions {
	return types.ActivityItemPermissions{CanReply: canReply, CanEdit: false, CanDelete: false}
}
