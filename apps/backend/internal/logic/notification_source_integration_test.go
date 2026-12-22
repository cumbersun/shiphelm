package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"os"
	"testing"
	"time"
)

func TestNotificationMongoExplicitSelfMentions(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set NOTIFICATIONS_TEST_MONGO_URI to an isolated local MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_test_" + uuid.NewString())
	defer db.Drop(ctx)
	now := time.Now().UTC()
	comment := func(id, author string, mention bool) activityCommentDocument {
		d := activityCommentDocument{ID: id, ObjectType: "requirement", ObjectID: "r", ItemType: "comment", Author: activityEventActor{ID: author, Type: "user"}, OccurredAt: now, CreatedAt: now, Sequence: 1}
		if mention {
			d.Mentions = []activityMentionDocument{{UserID: "me"}}
		}
		return d
	}
	self := comment("self-mention", "me", true)
	ordinary := comment("own-root", "me", false)
	other := comment("other-mention", "other", true)
	reply := comment("self-mentioned-reply", "me", true)
	reply.ItemType, reply.ParentItemID, reply.ParentItemType = "reply", other.ID, "comment"
	reply.OccurredAt = now.Add(time.Second)
	selfReply := comment("own-ordinary-reply", "me", false)
	selfReply.ItemType, selfReply.ParentItemID, selfReply.ParentItemType = "reply", ordinary.ID, "comment"
	selfReply.ReplyToAuthor = activityEventActor{ID: "me"}
	_, err = db.Collection(activityCommentsCollection).InsertMany(ctx, []any{self, ordinary, other, reply, selfReply})
	if err != nil {
		t.Fatal(err)
	}
	groups, err := NewActivityLogic(ctx, &svc.ServiceContext{MongoDB: db}).NotificationGroups("me", nil)
	if err != nil {
		t.Fatal(err)
	}
	byRoot := map[string]notifications.Group{}
	for _, g := range groups {
		byRoot[g.RootID] = g
	}
	if len(groups) != 2 || byRoot[self.ID].Count != 1 || byRoot[other.ID].Count != 2 || byRoot[other.ID].LatestID != reply.ID {
		t.Fatalf("explicit self mentions must notify; ordinary self replies must not: %+v", groups)
	}
}

func TestNotificationMongoAggregationAndHistorySearch(t *testing.T) {
	uri := os.Getenv("NOTIFICATIONS_TEST_MONGO_URI")
	if uri == "" {
		t.Skip("set NOTIFICATIONS_TEST_MONGO_URI to an isolated local MongoDB")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, ctxkey.UserIDKey, "me")
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(ctx)
	db := client.Database("notification_test_" + uuid.NewString())
	defer db.Drop(ctx)
	base := notificationFixtureTime(0, 0)
	doc := func(id, author, root, text string, sequence int64) activityCommentDocument {
		item := activityCommentDocument{ID: id, ObjectType: "requirement", ObjectID: "r", Author: activityEventActor{ID: author, Type: "user", Name: author}, ItemType: "comment", Content: activityContentDocument{Format: "markdown", Raw: text}, OccurredAt: base.Add(time.Duration(sequence) * time.Second), CreatedAt: base, Sequence: sequence}
		if root != "" {
			item.ItemType = "reply"
			item.ParentItemID = root
			item.ParentItemType = "comment"
		}
		return item
	}
	root := doc("root", "me", "", "自己创建的讨论", 1)
	old := doc("old", "other", "root", "旧的未读消息", 2)
	recent := doc("recent", "other", "root", "最近已读", 3)
	recent.WorkbenchReadBy = []string{"me"}
	ordinary := doc("ordinary", "third", "root", "特殊搜索词：排期冲突", 4)
	ordinary.ReplyToItemID = "old"
	ordinary.ReplyToAuthor = activityEventActor{ID: "other"}
	unrelated := doc("unrelated", "other", "", "无关讨论", 5)
	_, err = db.Collection(activityCommentsCollection).InsertMany(ctx, []any{root, old, recent, ordinary, unrelated})
	if err != nil {
		t.Fatal(err)
	}
	s := &svc.ServiceContext{MongoDB: db}
	l := NewActivityLogic(ctx, s)
	groups, err := l.NotificationGroups("me", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Count != 2 || groups[0].LatestID != "recent" || groups[0].UnreadVersion != notifications.Version(old.OccurredAt, 2, "old") {
		t.Fatalf("%+v", groups)
	}
	matches, err := l.SearchNotificationGroups(groups, "排期冲突")
	if err != nil || !matches[groups[0].ID] {
		t.Fatal(matches, err)
	}
	groups, err = l.NotificationGroups("me", []string{"old"})
	if err != nil || groups[0].UnreadVersion != "" {
		t.Fatal(groups, err)
	}
	reports := []any{}
	for i := 0; i < 22; i++ {
		report := doc(fmt.Sprintf("report-%02d", i), "abee", "", "汇报", int64(100+i))
		report.ObjectType = "task"
		report.ObjectID = "task-a"
		report.Author.Type = "system"
		report.Origin = &types.ActivityOrigin{Type: "task_progress_comment"}
		reports = append(reports, report)
	}
	if _, err := db.Collection(activityCommentsCollection).InsertMany(ctx, reports); err != nil {
		t.Fatal(err)
	}
	reportGroup := notifications.Group{Category: "abee", ObjectType: "task", ObjectID: "task-a", RootID: "report-21", At: base.Add(121 * time.Second).UnixMilli()}
	first, err := l.NotificationReports(reportGroup, "")
	if err != nil || len(first.Items) != 20 || !first.HasMore {
		t.Fatalf("%+v %v", first, err)
	}
	second, err := l.NotificationReports(reportGroup, first.NextCursor)
	if err != nil || len(second.Items) != 1 || second.HasMore || second.Items[0].ID != "report-00" {
		t.Fatalf("%+v %v", second, err)
	}
	detail, err := l.NotificationDetail(groups[0], "")
	if err != nil || len(detail.Items) != 1 || len(detail.Replies) != 3 {
		t.Fatalf("%+v %v", detail, err)
	}
}
