package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNotificationWindowAndLargeInbox(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	ctx := context.Background()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_window_test_" + uuid.NewString())
	defer db.Drop(ctx)
	now := time.Now().UTC().Truncate(time.Millisecond)
	doc := func(id, root string, at time.Time, read bool) bson.M {
		d := bson.M{"id": id, "object_type": "requirement", "object_id": "r", "item_type": "comment", "author": bson.M{"id": "other", "type": "user"}, "mentions": bson.A{bson.M{"user_id": "me"}}, "occurred_at": at, "content": bson.M{"raw": id}, "sequence": int64(1)}
		if root != "" {
			d["item_type"] = "reply"
			d["parent_item_id"] = root
			d["parent_item_type"] = "comment"
		}
		if read {
			d["workbench_read_by"] = bson.A{"me"}
		}
		return d
	}
	_, err = db.Collection(activityCommentsCollection).InsertMany(ctx, []any{doc("expired", "", now.Add(-61*24*time.Hour), false), doc("old-root", "", now.Add(-90*24*time.Hour), false), doc("recent", "old-root", now.Add(-time.Hour), true)})
	if err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	for _, summary := range []bool{false, true} {
		groups, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", nil, nil, nil, nil, summary))
		if err != nil || len(groups) != 1 {
			t.Fatalf("recent groups=%d err=%v", len(groups), err)
		}
		if groups[0].UnreadVersion != "" || groups[0].Count != 1 || groups[0].RootID != "old-root" {
			t.Fatalf("expired unread resurrected: %+v", groups[0])
		}
		matches, err := l.SearchNotificationGroups(groups, "old-root")
		if err != nil || len(matches) != 0 {
			t.Fatalf("expired body searchable: %v %v", matches, err)
		}
		if !summary {
			detail, err := l.NotificationDetail(groups[0], "")
			if err != nil || len(detail.Items) != 0 || len(detail.Replies) != 1 || detail.Replies[0].ID != "recent" {
				t.Fatalf("old root / recent reply detail: %+v %v", detail, err)
			}
		}
	}
	docs := make([]any, 0, 5100)
	for i := 0; i < 5100; i++ {
		docs = append(docs, doc(fmt.Sprintf("large-%d", i), "", now, false))
	}
	if _, err = db.Collection(activityCommentsCollection).InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	for _, summary := range []bool{false, true} {
		groups, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", nil, nil, nil, nil, summary))
		if err != nil || len(groups) != 5101 {
			t.Fatalf("large inbox truncated/failed: %d %v", len(groups), err)
		}
		unread := 0
		for _, g := range groups {
			if g.WithState(notifications.State{}).Unread {
				unread++
			}
		}
		if unread != 5100 {
			t.Fatal("unread", unread)
		}
	}
}

func TestNotificationWindowBoundaryAndAbeeUnion(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	ctx := notifications.WithWindow(context.Background())
	start := notifications.WindowStart(ctx)
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_window_test_" + uuid.NewString())
	defer db.Drop(ctx)
	docs := []any{
		bson.M{"id": "old-own-root", "object_type": "requirement", "object_id": "r", "item_type": "comment", "author": bson.M{"id": "me", "type": "user"}, "occurred_at": start.Add(-time.Hour)},
		bson.M{"id": "boundary-reply", "object_type": "requirement", "object_id": "r", "item_type": "reply", "parent_item_id": "old-own-root", "parent_item_type": "comment", "author": bson.M{"id": "other", "type": "user"}, "occurred_at": start},
	}
	for i, at := range []time.Time{start.Add(-time.Millisecond), start} {
		docs = append(docs, bson.M{"id": fmt.Sprintf("report-%d", i), "object_type": "task", "object_id": "t", "item_type": "comment", "author": bson.M{"id": "abee", "type": "system"}, "origin": bson.M{"type": "task_progress_daily"}, "occurred_at": at, "workbench_read_by": bson.A{"me"}})
	}
	if _, err = db.Collection(activityCommentsCollection).InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	l := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db})
	for _, summary := range []bool{false, true} {
		groups, err := l.aggregateNotificationGroups(notificationAggregationPipeline("me", nil, []string{"old-own-root"}, []string{"t"}, nil, summary, start))
		if err != nil || len(groups) != 2 {
			t.Fatalf("boundary/old-root eligibility %d %v", len(groups), err)
		}
		for _, g := range groups {
			if g.Count != 1 {
				t.Fatal("expired report counted", g)
			}
			if g.Category == "abee" && g.WithState(notifications.State{}).Unread {
				t.Fatal("legacy read changed", g)
			}
		}
	}
}

func TestNotificationAggregationTransfersOnlyPreview(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("isolated Mongo required")
	}
	ctx := context.Background()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_window_test_" + uuid.NewString())
	defer db.Drop(ctx)
	for i, body := range []string{strings.Repeat("中文🙂", 79) + "   " + strings.Repeat("正文", 10000), "\u0085\u00a0  ", "\x00保留空字符\u2000", "\u2000" + strings.Repeat("正文", 10000)} {
		doc := activityCommentDocument{ID: fmt.Sprint(i), ObjectType: "requirement", ObjectID: "r", ItemType: "comment", Title: "  备用标题  ", OccurredAt: time.Now(), Content: activityContentDocument{Raw: body}}
		encoded, err := bson.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		var raw bson.M
		bson.Unmarshal(encoded, &raw)
		raw["mentions"] = bson.A{bson.M{"user_id": "me"}}
		delete(raw, "deleted_at")
		if _, err = db.Collection(activityCommentsCollection).InsertOne(ctx, raw); err != nil {
			t.Fatal(err)
		}
		pipeline := notificationAggregationPipeline("me", nil, nil, nil, nil, false)
		cur, err := db.Collection(activityCommentsCollection).Aggregate(ctx, pipeline)
		if err != nil {
			t.Fatal(err)
		}
		for cur.Next(ctx) {
			if len(cur.Current) > 4000 {
				t.Fatalf("list transfers full message: %d bytes", len(cur.Current))
			}
		}
		cur.Close(ctx)
		groups, err := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db}).aggregateNotificationGroups(pipeline)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, g := range groups {
			if g.RootID == doc.ID {
				found = true
				if g.Preview != notificationGroupFromDocument(doc).Preview {
					t.Fatalf("preview changed: %q", g.Preview)
				}
			}
		}
		if !found {
			t.Fatal("missing group")
		}
	}
}
