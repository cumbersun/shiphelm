package logic

import (
	"gateai_aicp/apps/backend/internal/notifications"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

// Keep only the latest position and unread position per conversation. Using an
// ordered tuple for the maximum avoids sorting all events before grouping.
func (l *ActivityLogic) NotificationIndicatorGroups(user string, legacyReadIDs []string) ([]notifications.Group, error) {
	roots, tasks, bugs, err := l.notificationMembership(user)
	if err != nil {
		return nil, err
	}
	pipeline := notificationSourcePipeline(user, roots, tasks, bugs, notifications.WindowStart(l.ctx))
	abee, root, read := notificationGrouping(user, legacyReadIDs)
	latest := bson.D{
		{Key: "occurred_at", Value: "$occurred_at"},
		{Key: "sequence", Value: bson.M{"$ifNull": bson.A{"$sequence", nil}}},
		{Key: "id", Value: "$id"},
		{Key: "object_type", Value: "$object_type"},
		{Key: "object_id", Value: "$object_id"},
		{Key: "item_type", Value: "$item_type"},
		{Key: "parent_item_id", Value: "$parent_item_id"},
		{Key: "parent_item_type", Value: "$parent_item_type"},
		{Key: "author", Value: bson.M{"id": "$author.id", "type": "$author.type"}},
		{Key: "origin", Value: bson.M{"type": "$origin.type"}},
	}
	unread := bson.D{{Key: "at", Value: "$occurred_at"}, {Key: "sequence", Value: "$sequence"}, {Key: "id", Value: "$id"}}
	pipeline = append(pipeline, mongo.Pipeline{
		{{Key: "$group", Value: bson.M{
			"_id": bson.M{
				"category": bson.M{"$cond": bson.A{abee, "abee", "collaboration"}},
				"root":     bson.M{"$cond": bson.A{abee, "", root}},
				"type":     "$object_type",
				"object":   "$object_id",
			},
			"latest": bson.M{"$max": latest},
			"unread": bson.M{"$max": bson.M{"$cond": bson.A{read, nil, unread}}},
		}}},
		{{Key: "$project", Value: bson.M{"_id": 0, "latest": 1, "unread": 1}}},
	}...)
	return l.aggregateNotificationGroups(pipeline)
}
