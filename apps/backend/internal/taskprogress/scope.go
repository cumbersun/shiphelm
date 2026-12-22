package taskprogress

import "gateai_aicp/apps/backend/internal/review"

// taskProgressWorkItemScopeSQL covers manual replay, context reads and result
// writes. Daily scans and automatic Backend triggers use the narrower
// requirement work-item scope.
func taskProgressWorkItemScopeSQL(alias string) string {
	return "(" + alias + ".work_item_type = 'requirement' OR (" +
		alias + ".work_item_type = '" + review.WorkItemTypeReview + "' AND " +
		alias + ".extra #>> '{review,reviewType}' IN ('" + review.TypeRequirementInfo + "', '" + review.TypeRequirementQuality + "')))"
}
