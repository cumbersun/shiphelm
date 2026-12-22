package logic

import (
	"gateai_aicp/apps/backend/internal/notifications"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"strings"
	"time"
)

// ResolveNotificationTargets treats the version's source ID as an untrusted
// lookup hint, never as permission. Recompute the conversation key from server
// data; eligibility and current object permissions are checked by the caller.
// Return valid locators even when some hints are missing/purged/legacy. The
// caller may recover the remaining IDs from an owned snapshot before discovery.
func (l *ActivityLogic) ResolveNotificationTargets(targets []notifications.Target) ([]notifications.Group, bool, error) {
	if len(targets) == 0 {
		return nil, false, nil
	}
	ids := []string{}
	sourceIDs := make([]string, len(targets))
	for i, t := range targets {
		parts := strings.SplitN(t.Version, ":", 3)
		if len(parts) != 3 || parts[2] == "" {
			continue
		}
		sourceIDs[i] = parts[2]
		ids = append(ids, parts[2])
	}
	if len(ids) == 0 {
		return nil, false, nil
	}
	cur, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, bson.M{"id": bson.M{"$in": ids}}, options.Find().SetProjection(bson.M{"id": 1, "object_type": 1, "object_id": 1, "item_type": 1, "parent_item_id": 1, "parent_item_type": 1, "author": 1, "origin": 1}))
	if err != nil {
		return nil, false, err
	}
	defer cur.Close(l.ctx)
	found := map[string]notifications.Group{}
	for cur.Next(l.ctx) {
		var doc activityCommentDocument
		if err := cur.Decode(&doc); err != nil {
			return nil, false, err
		}
		found[doc.ID] = notificationGroupFromDocument(doc)
	}
	if err := cur.Err(); err != nil {
		return nil, false, err
	}
	groups := []notifications.Group{}
	complete := true
	seen := map[string]bool{}
	for i, t := range targets {
		g, ok := found[sourceIDs[i]]
		if !ok || g.ID != t.ID {
			complete = false
			continue
		}
		if !seen[g.ID] {
			groups = append(groups, g)
			seen[g.ID] = true
		}
	}
	return groups, complete, nil
}

func notificationTargetFilter(groups []notifications.Group) bson.M {
	branches := bson.A{}
	for _, g := range groups {
		abee := bson.M{"author.type": "system", "author.id": "abee", "origin.type": bson.M{"$in": bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}}
		b := bson.M{"object_type": g.ObjectType, "object_id": g.ObjectID}
		if g.Category == "abee" {
			b["$and"] = bson.A{abee}
		} else {
			b["$nor"] = bson.A{abee}
			b["$or"] = bson.A{bson.M{"item_type": bson.M{"$ne": "reply"}, "id": g.RootID}, bson.M{"item_type": "reply", "parent_item_id": g.RootID}}
		}
		branches = append(branches, b)
	}
	return bson.M{"$or": branches}
}

func notificationTargetPipeline(user string, reads, roots, tasks, bugs []string, groups []notifications.Group, starts ...time.Time) mongo.Pipeline {
	pipeline := notificationAggregationPipeline(user, reads, roots, tasks, bugs, false, starts...)
	scope := notificationTargetFilter(groups)
	// Restrict every union branch before sort/group, while retaining its existing
	// recipient predicate and mutual exclusion (no double-counting explicit @).
	for _, stage := range pipeline {
		for _, entry := range stage {
			if entry.Key == "$match" {
				m := entry.Value.(bson.M)
				m["$and"] = append(m["$and"].(bson.A), scope)
			}
			if entry.Key == "$unionWith" {
				union := entry.Value.(bson.M)
				for _, inner := range union["pipeline"].(mongo.Pipeline) {
					for _, e := range inner {
						if e.Key == "$match" {
							m := e.Value.(bson.M)
							m["$and"] = append(m["$and"].(bson.A), scope)
						}
					}
				}
			}
		}
	}
	return pipeline
}

func (l *ActivityLogic) NotificationTargetGroups(user string, reads []string, groups []notifications.Group) ([]notifications.Group, error) {
	// Only roots in target conversations can contribute implicit replies.
	objects := bson.A{}
	for _, g := range groups {
		objects = append(objects, bson.M{"object_type": g.ObjectType, "object_id": g.ObjectID})
	}
	rootFilter := bson.M{"author.id": user, "item_type": bson.M{"$in": bson.A{"comment", "topic"}}, "deleted_at": bson.M{"$exists": false}, "publish_ready": bson.M{"$ne": false}, "$or": objects}
	raw, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Distinct(l.ctx, "id", rootFilter)
	if err != nil {
		return nil, err
	}
	roots := []string{}
	for _, id := range raw {
		if s, ok := id.(string); ok {
			roots = append(roots, s)
		}
	}
	// Keep assignment and excluded-space rules in their existing shared helpers.
	taskIDs, bugIDs := []string{}, []string{}
	for _, g := range groups {
		if g.ObjectType == "task" {
			taskIDs = append(taskIDs, g.ObjectID)
		}
		if g.ObjectType == "bug" {
			bugIDs = append(bugIDs, g.ObjectID)
		}
	}
	tasks, err := l.workbenchInboxAssignedTaskIDs(user, taskIDs)
	if err != nil {
		return nil, err
	}
	bugs, err := l.workbenchInboxAssignedBugIDs(user, bugIDs)
	if err != nil {
		return nil, err
	}
	return l.aggregateNotificationGroups(notificationTargetPipeline(user, reads, roots, tasks, bugs, groups, notifications.WindowStart(l.ctx)))
}
