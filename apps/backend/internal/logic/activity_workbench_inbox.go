package logic

import (
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
)

// Current task assignees have task access under workbench visibility rules.
// Only IDs from PostgreSQL enter the Abee branch; neither client input nor a
// comment's next_handler_user_id grants inbox membership. No mentions are added.
func (l *ActivityLogic) workbenchInboxAssignedTaskIDs(userID string, candidates ...[]string) ([]string, error) {
	if len(candidates) > 0 && len(candidates[0]) == 0 {
		return nil, nil
	}
	if strings.TrimSpace(userID) == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").
		Where("assignee_user_id = ? AND deleted_at IS NULL", userID)
	if excluded := l.svcCtx.Conf().Workbench.ExcludedSpaceIDs; len(excluded) > 0 {
		query = query.Where(`NOT EXISTS (
			SELECT 1 FROM requirements r
			JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
			WHERE r.id::text = work_items.requirement_id AND r.deleted_at IS NULL
			AND p.space_id::text IN ?
		)`, excluded)
	}
	if len(candidates) > 0 {
		query = query.Where("id::text IN ?", candidates[0])
	}
	var ids []string
	err := query.Pluck("id::text", &ids).Error
	return ids, err
}

// Bug inbox membership follows all current assignees through linked work items,
// matching the progress engine; the legacy single assignee field may be stale.
func (l *ActivityLogic) workbenchInboxAssignedBugIDs(userID string, candidates ...[]string) ([]string, error) {
	if len(candidates) > 0 && len(candidates[0]) == 0 {
		return nil, nil
	}
	if strings.TrimSpace(userID) == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, nil
	}
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").
		Where(`bugs.deleted_at IS NULL AND EXISTS (
			SELECT 1 FROM bug_work_items bw
			JOIN work_items wi ON wi.id = bw.work_item_id
			WHERE bw.bug_id = bugs.id AND wi.assignee_user_id = ? AND wi.deleted_at IS NULL
		)`, userID)
	if excluded := l.svcCtx.Conf().Workbench.ExcludedSpaceIDs; len(excluded) > 0 {
		query = query.Where("(space_id IS NULL OR space_id::text NOT IN ?)", excluded).
			Where(`NOT EXISTS (SELECT 1 FROM projects p WHERE p.id = bugs.project_id
                AND p.deleted_at IS NULL AND p.space_id::text IN ?)`, excluded).
			Where(`NOT EXISTS (SELECT 1 FROM requirements r JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL
                WHERE r.id = bugs.requirement_id AND r.deleted_at IS NULL AND p.space_id::text IN ?)`, excluded)
	}
	if len(candidates) > 0 {
		query = query.Where("id::text IN ?", candidates[0])
	}
	var ids []string
	err := query.Pluck("id::text", &ids).Error
	return ids, err
}

// Listing and marking read share the same eligibility predicate. A single OR
// keeps a comment that also explicitly mentions the user from appearing twice.
func activityWorkbenchInboxFilter(userID string, since time.Time, assignedTaskIDs, assignedBugIDs []string) bson.M {
	filter := bson.M{
		"object_type": bson.M{"$in": bson.A{
			string(types.ActivityObjectTypeRequirement),
			string(types.ActivityObjectTypeTask),
			string(types.ActivityObjectTypeProject),
			string(types.ActivityObjectTypeBug),
			string(types.ActivityObjectTypeMission),
		}},
		"item_type":        bson.M{"$in": bson.A{"comment", "topic", "reply"}},
		"occurred_at":      bson.M{"$gte": since.UTC()},
		"deleted_at":       bson.M{"$exists": false},
		"publish_ready":    bson.M{"$ne": false},
		"mentions.user_id": userID,
	}
	branches := bson.A{bson.M{"mentions.user_id": userID}}
	if len(assignedTaskIDs) > 0 {
		branches = append(branches, bson.M{
			"object_type": "task", "object_id": bson.M{"$in": assignedTaskIDs},
			"item_type": "comment", "author.type": "system", "author.id": "abee",
			"origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily"}},
		})
	}
	if len(assignedBugIDs) > 0 {
		branches = append(branches, bson.M{
			"object_type": "bug", "object_id": bson.M{"$in": assignedBugIDs},
			"item_type": "comment", "author.type": "system", "author.id": "abee",
			"origin.type": "bug_progress",
		})
	}
	if len(branches) > 1 {
		delete(filter, "mentions.user_id")
		filter["$or"] = branches
	}
	return filter
}
