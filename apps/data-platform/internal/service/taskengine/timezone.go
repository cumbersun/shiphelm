package taskengine

import (
	"fmt"
	"time"

	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
)

const taskEngineTimezone = "Asia/Shanghai"

var taskEngineLocation = func() *time.Location {
	location, err := time.LoadLocation(taskEngineTimezone)
	if err != nil {
		panic(fmt.Sprintf("load %s: %v", taskEngineTimezone, err))
	}
	return location
}()

// instantInShanghai keeps the instant and changes only its presentation zone.
func instantInShanghai(value time.Time) time.Time {
	if value.IsZero() {
		return value
	}
	return value.In(taskEngineLocation)
}

// calendarTimeInShanghai preserves the legacy requirement release date label.
// Work-item schedules use scheduleTimeInShanghai instead; they are real instants.
func calendarTimeInShanghai(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return value
	}
	year, month, day := value.Date()
	hour, minute, second := value.Clock()
	normalized := time.Date(year, month, day, hour, minute, second, value.Nanosecond(), taskEngineLocation)
	return &normalized
}

// Work-item schedules are RFC3339 instants, including Shanghai day boundaries.
// Keep their instant so 16:00Z is the following calendar day, not 16:00 +08:00.
func scheduleTimeInShanghai(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return value
	}
	normalized := instantInShanghai(*value)
	return &normalized
}

func instantDateInShanghai(value time.Time) time.Time {
	localized := instantInShanghai(value)
	year, month, day := localized.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, taskEngineLocation)
}

func calendarDateInShanghai(value time.Time) time.Time {
	return instantDateInShanghai(value)
}

func normalizeCommentTimezone(comment backendclient.Comment) backendclient.Comment {
	comment.CreatedAt = instantInShanghai(comment.CreatedAt)
	comment.UpdatedAt = instantInShanghai(comment.UpdatedAt)
	return comment
}

func normalizeCommentsTimezone(comments []backendclient.Comment) []backendclient.Comment {
	for index := range comments {
		comments[index] = normalizeCommentTimezone(comments[index])
	}
	return comments
}

func normalizeRequirementContextTimezone(requirement backendclient.RequirementContext) backendclient.RequirementContext {
	requirement.ExpectedReleaseAt = calendarTimeInShanghai(requirement.ExpectedReleaseAt)
	return requirement
}

func normalizeWorkItemContextTimezone(workItem backendclient.WorkItemContext) backendclient.WorkItemContext {
	workItem.Timezone = taskEngineTimezone
	workItem.CreatedAt = instantInShanghai(workItem.CreatedAt)
	workItem.PlannedStartAt = scheduleTimeInShanghai(workItem.PlannedStartAt)
	workItem.PlannedEndAt = scheduleTimeInShanghai(workItem.PlannedEndAt)
	workItem.WorkItemUpdatedAt = instantInShanghai(workItem.WorkItemUpdatedAt)
	workItem.FetchedAt = instantInShanghai(workItem.FetchedAt)
	workItem.WorkItemComments = normalizeCommentsTimezone(workItem.WorkItemComments)
	workItem.RequirementComments = normalizeCommentsTimezone(workItem.RequirementComments)
	if workItem.Requirement != nil {
		requirement := normalizeRequirementContextTimezone(*workItem.Requirement)
		workItem.Requirement = &requirement
	}
	return workItem
}

func normalizeRequirementBundleTimezone(bundle backendclient.RequirementBundle) backendclient.RequirementBundle {
	bundle.Requirement = normalizeRequirementContextTimezone(bundle.Requirement)
	bundle.Comments = normalizeCommentsTimezone(bundle.Comments)
	bundle.FetchedAt = instantInShanghai(bundle.FetchedAt)
	for index := range bundle.CandidateWorkItems {
		bundle.CandidateWorkItems[index].PlannedStartAt = scheduleTimeInShanghai(bundle.CandidateWorkItems[index].PlannedStartAt)
		bundle.CandidateWorkItems[index].PlannedEndAt = scheduleTimeInShanghai(bundle.CandidateWorkItems[index].PlannedEndAt)
	}
	return bundle
}
