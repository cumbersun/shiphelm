package logic

import "time"

// Search, groups and total all call this boundary. Request spaces only narrow
// the authenticated scope; omitting space never removes authorization.
func (l *SearchQueryLogic) buildFeedbackSpaceScope(req *QuerySearchRequest) (string, []any, error) {
	scope, err := getFeedbackReadScope(l.ctx, l.svcCtx)
	if err != nil {
		return "", nil, err
	}
	condition, args := scope.where(mergeSpaceIDs(req.SpaceID, req.SpaceIDs))
	if condition == "1 = 0" {
		return condition, args, nil
	}
	return condition + " AND f.deleted_at IS NULL", args, nil
}

func feedbackQueryItems(rows []map[string]interface{}) []map[string]interface{} {
	items := make([]map[string]interface{}, 0, len(rows))
	fields := map[string]string{
		"id": "id", "feedback_no": "feedbackNo", "title": "title", "feedback_type": "feedbackType",
		"space_id": "spaceId", "stage": "stage", "current_step": "currentStep", "is_suspended": "isSuspended",
		"resolution": "resolution", "version": "version", "business_id": "businessId", "created_by": "createdById",
		"business_name": "businessName", "current_assignees": "currentAssignees",
		"created_at": "createdAt", "updated_at": "updatedAt", "closed_at": "closedAt",
		"terminated_at": "terminatedAt",
	}
	for _, row := range rows {
		item := map[string]interface{}{}
		for column, key := range fields {
			if value, exists := row[column]; exists {
				if bytes, ok := value.([]byte); ok {
					value = string(bytes)
				}
				if timestamp, ok := value.(time.Time); ok {
					value = toUnixTimestamp(timestamp)
				}
				item[key] = value
			}
		}
		if row["terminated_at"] != nil {
			item["listState"] = "terminated"
			item["isTerminated"] = true
		} else if suspended, _ := row["is_suspended"].(bool); suspended {
			item["listState"] = "suspended"
		} else {
			item["listState"] = item["stage"]
		}
		items = append(items, item)
	}
	return items
}
