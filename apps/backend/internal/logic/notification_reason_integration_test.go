package logic

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

// Exercise the real aggregation and both wire formats: presentation metadata must
// follow the latest eligible event, without changing grouping or read versions.
func TestNotificationMongoMessageReasons(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_reason_test_" + uuid.NewString())
	defer db.Drop(ctx)
	now := time.Now().UTC().Truncate(time.Millisecond)
	doc := func(id, root string, at int, mentions bool) bson.M {
		d := bson.M{"id": id, "object_type": "requirement", "object_id": "req", "item_type": "comment", "author": bson.M{"id": "other", "type": "user"}, "occurred_at": now.Add(time.Duration(at) * time.Second), "sequence": int64(at), "content": bson.M{"raw": id}}
		if root != "" {
			d["item_type"], d["parent_item_id"], d["parent_item_type"] = "reply", root, "comment"
		}
		if mentions {
			d["mentions"] = bson.A{bson.M{"user_id": "me"}}
		}
		return d
	}
	mention := doc("mention", "", 1, true)
	reply := doc("reply", "mention", 2, false)
	reply["reply_to_author"] = bson.M{"id": "me"}
	reply["reply_to_item_id"] = "mine"
	implicit := doc("implicit", "own-root", 3, false)
	both := doc("both", "both-root", 4, true)
	both["reply_to_author"] = bson.M{"id": "me"}
	self := doc("self", "", 5, true)
	self["author"] = bson.M{"id": "me", "type": "user"}
	excluded := doc("excluded", "own-root", 6, false)
	excluded["reply_to_item_id"] = "other-reply"
	excluded["reply_to_author"] = bson.M{"id": "other"}
	report := doc("report", "", 7, true)
	report["author"] = bson.M{"id": "abee", "type": "system"}
	report["origin"] = bson.M{"type": "task_progress_daily"}
	if _, err = db.Collection(activityCommentsCollection).InsertMany(ctx, []any{mention, reply, implicit, both, self, excluded, report}); err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	for _, summary := range []bool{false, true} {
		pipeline := notificationAggregationPipeline("me", []string{"reply"}, []string{"own-root"}, nil, nil, summary)
		groups, err := l.aggregateNotificationGroups(pipeline)
		if err != nil {
			t.Fatal(err)
		}
		if len(groups) != 5 {
			t.Fatalf("group count changed: %+v", groups)
		}
		want := map[string]string{"reply": "reply", "implicit": "reply", "both": "mention", "self": "mention", "report": "report"}
		for _, g := range groups {
			wire, _ := json.Marshal(g)
			var response map[string]any
			if err := json.Unmarshal(wire, &response); err != nil {
				t.Fatal(err)
			}
			if response["reason"] != want[g.LatestID] {
				t.Fatalf("summary=%v latest=%s reason=%v want=%s", summary, g.LatestID, response["reason"], want[g.LatestID])
			}
			if g.LatestID == "reply" && (g.Count != 2 || g.RootID != "mention" || g.UnreadVersion != notificationDocumentVersion(now.Add(time.Second), 1, "mention")) {
				t.Fatalf("aggregation/read hole changed: %+v", g)
			}
			data, err := bson.Marshal(g)
			if err != nil {
				t.Fatal(err)
			}
			var snapshot notifications.Group
			if err := bson.Unmarshal(data, &snapshot); err != nil {
				t.Fatal(err)
			}
			after, _ := json.Marshal(snapshot)
			if string(after) != string(wire) {
				t.Fatal("snapshot lost message metadata")
			}
		}
		// Snapshot/target pages use the same classification as the first page.
		targets, err := l.aggregateNotificationGroups(notificationTargetPipeline("me", nil, []string{"own-root"}, nil, nil, groups))
		if err != nil || len(targets) != 5 {
			t.Fatalf("target groups=%v error=%v", targets, err)
		}
		for _, g := range targets {
			wire, _ := json.Marshal(g)
			var response map[string]any
			_ = json.Unmarshal(wire, &response)
			if response["reason"] != want[g.LatestID] {
				t.Fatalf("target reason=%v", response)
			}
		}
	}
}
