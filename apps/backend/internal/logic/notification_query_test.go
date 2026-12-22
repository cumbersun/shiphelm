package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"reflect"
	"sort"
	"testing"
	"time"
)

// Frozen pre-optimization query is the compatibility oracle, not the new builder.
func legacyNotificationPipeline(user string, legacyReadIDs, roots, tasks, bugs []string) mongo.Pipeline {
	if legacyReadIDs == nil {
		legacyReadIDs = []string{}
	}
	abee := bson.M{"$and": bson.A{bson.M{"$eq": bson.A{"$author.type", "system"}}, bson.M{"$eq": bson.A{"$author.id", "abee"}}, bson.M{"$in": bson.A{"$origin.type", bson.A{"task_progress_comment", "task_progress_daily", "bug_progress"}}}}}
	root := bson.M{"$cond": bson.A{bson.M{"$eq": bson.A{"$item_type", "reply"}}, "$parent_item_id", "$id"}}
	read := bson.M{"$or": bson.A{bson.M{"$in": bson.A{user, bson.M{"$ifNull": bson.A{"$workbench_read_by", bson.A{}}}}}, bson.M{"$in": bson.A{"$id", legacyReadIDs}}}}
	// The first unread document is selected separately to preserve holes in legacy read history.
	pipeline := mongo.Pipeline{
		{{Key: "$match", Value: notificationSourceFilter(user, roots, tasks, bugs)}},
		{{Key: "$set", Value: bson.M{"notification_category": bson.M{"$cond": bson.A{abee, "abee", "collaboration"}}, "notification_root": bson.M{"$cond": bson.A{abee, "", root}}, "notification_read": read}}},
		{{Key: "$sort", Value: bson.D{{Key: "occurred_at", Value: -1}, {Key: "sequence", Value: -1}, {Key: "id", Value: -1}}}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"category": "$notification_category", "objectType": "$object_type", "objectId": "$object_id", "root": "$notification_root"}, "latest": bson.M{"$first": "$$ROOT"}, "count": bson.M{"$sum": 1}, "unread": bson.M{"$max": bson.M{"$cond": bson.A{"$notification_read", nil, bson.D{{Key: "at", Value: "$occurred_at"}, {Key: "sequence", Value: "$sequence"}, {Key: "id", Value: "$id"}}}}}}}},
		{{Key: "$limit", Value: notifications.MaxGroups + 1}},
	}

	return pipeline
}

func TestNotificationMongoSplitMatchesLegacy(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set NOTIFICATIONS_TEST_MONGO_URI to isolated local MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_test_" + uuid.NewString())
	defer db.Drop(ctx)
	now := notificationFixtureTime(0, 0)
	docs := []any{}
	add := func(id, typ, obj string, abee, mention bool) activityCommentDocument {
		d := activityCommentDocument{ID: id, ObjectType: typ, ObjectID: obj, ItemType: "comment", Author: activityEventActor{Type: "user", ID: "other", Name: "姓名"}, Content: activityContentDocument{Raw: "完整内容", Format: "markdown"}, OccurredAt: now, CreatedAt: now, Sequence: int64(len(docs) + 1)}
		if abee {
			d.Author.Type = "system"
			d.Author.ID = "abee"
			origin := "task_progress_comment"
			if typ == "bug" {
				origin = "bug_progress"
			}
			d.Origin = &types.ActivityOrigin{Type: origin}
		}
		if mention {
			d.Mentions = []activityMentionDocument{{UserID: "me"}}
		}
		return d
	}
	for _, typ := range []string{"task", "bug"} {
		first := add(typ+"-old", typ, typ+"-assigned", true, true)
		docs = append(docs, first)
		latest := add(typ+"-new", typ, typ+"-assigned", true, false)
		latest.WorkbenchReadBy = []string{"me"}
		docs = append(docs, latest)
		docs = append(docs, add(typ+"-unassigned-mentioned", typ, typ+"-unassigned", true, true))
		docs = append(docs, add(typ+"-unassigned-hidden", typ, typ+"-hidden", true, false))
		docs = append(docs, add(typ+"-human", typ, typ+"-assigned", false, true))
	}
	for _, typ := range []string{"requirement", "project", "mission", "feedback"} {
		d := add(typ, typ, typ, false, true)
		d.Author.ID = "me"
		docs = append(docs, d)
	}
	root := add("root", "requirement", "r", false, false)
	root.Author.ID = "me"
	docs = append(docs, root)
	reply := add("reply", "requirement", "r", false, true)
	reply.ItemType = "reply"
	reply.ParentItemID = "root"
	reply.ParentItemType = "comment"
	reply.ReplyToAuthor = activityEventActor{ID: "me"}
	docs = append(docs, reply)
	self := reply
	self.ID = "self-reply-hidden"
	self.Author.ID = "me"
	self.Mentions = nil
	docs = append(docs, self)
	deleted := add("deleted", "task", "task-assigned", true, true)
	deleted.DeletedAt = &now
	docs = append(docs, deleted)
	pending := bson.M{"id": "pending", "object_type": "task", "object_id": "task-assigned", "item_type": "comment", "author": bson.M{"id": "abee", "type": "system"}, "origin": bson.M{"type": "task_progress_daily"}, "reply_request_hash": "pending", "reply_ready": false, "occurred_at": now}
	docs = append(docs, pending)
	if _, err := db.Collection(activityCommentsCollection).InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	roots, tasks, bugs := []string{"root"}, []string{"task-assigned"}, []string{"bug-assigned"}
	for _, reads := range [][]string{nil, {"task-old", "bug-old"}} {
		old, err := l.aggregateNotificationGroups(legacyNotificationPipeline("me", reads, roots, tasks, bugs))
		if err != nil {
			t.Fatal(err)
		}
		full, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", reads, roots, tasks, bugs, false))
		if err != nil {
			t.Fatal(err)
		}
		compact, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", reads, roots, tasks, bugs, true))
		if err != nil {
			t.Fatal(err)
		}
		ordered := func(g []notifications.Group) { sort.Slice(g, func(i, j int) bool { return g[i].ID < g[j].ID }) }
		ordered(old)
		ordered(full)
		ordered(compact)
		// The new reason is presentation metadata; all prior grouping, versions,
		// previews and counters must remain byte-for-byte equivalent.
		withoutReasons := append([]notifications.Group(nil), full...)
		for i := range withoutReasons {
			withoutReasons[i].Reason = ""
		}
		if !reflect.DeepEqual(old, withoutReasons) {
			t.Fatalf("changed message grouping: old=%+v new=%+v", old, full)
		}
		if len(full) != 11 || len(compact) != len(full) {
			t.Fatalf("unexpected groups %d / %d", len(full), len(compact))
		}
		for i, g := range full {
			c := compact[i]
			if c.ID != g.ID || c.Version != g.Version || c.UnreadVersion != g.UnreadVersion || c.ObjectType != g.ObjectType || c.ObjectID != g.ObjectID || c.Count != g.Count || c.Reason != g.Reason {
				t.Fatalf("summary changed state: %+v / %+v", g, c)
			}
			if c.Preview != "" || c.Author != "" || c.AvatarURL != "" {
				t.Fatal("summary fetched display content")
			}
			for _, state := range []notifications.State{{}, {Value: notifications.Value{ReadThrough: g.Version}}, {Value: notifications.Value{ArchiveThrough: g.Version}}, {Value: notifications.Value{ManualUnread: true, ReadThrough: g.Version}}} {
				a, b := g.WithState(state), c.WithState(state)
				if a.Unread != b.Unread || a.Archived != b.Archived {
					t.Fatal("summary state mismatch")
				}
			}
		}
	}
}
