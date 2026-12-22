package logic

import (
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"testing"
)

func TestNotificationGroupingContract(t *testing.T) {
	doc := activityCommentDocument{ID: "r", ObjectType: "task", ObjectID: "t", ItemType: "reply", ParentItemID: "root", ParentItemType: "topic", OccurredAt: notificationFixtureTime(100, 0), Sequence: 2}
	g := notificationGroupFromDocument(doc)
	if g.RootID != "root" || g.RootType != "topic" || g.Category != "collaboration" {
		t.Fatal(g)
	}
	if g.Version != notifications.Version(doc.OccurredAt, 2, "r") {
		t.Fatal(g.Version)
	}
	doc.Author = activityEventActor{Type: "system", ID: "abee"}
	doc.ItemType = "comment"
	doc.ParentItemID = ""
	doc.Origin = nil
	if notificationGroupFromDocument(doc).Category != "collaboration" {
		t.Fatal("display name cannot grant Abee grouping")
	}
}
func TestNotificationFilterIncludesDirectRepliesAndFeedbackWithoutTimeWindow(t *testing.T) {
	f := notificationSourceFilter("me", []string{"mine"}, nil, nil)
	if _, ok := f["occurred_at"]; ok {
		t.Fatal("history truncated")
	}
	raw, _ := bson.MarshalExtJSON(f, false, false)
	for _, word := range []string{"feedback", "reply_to_author.id", "parent_item_id", "author.id"} {
		if !containsNotificationJSON(raw, word) {
			t.Fatal(word, string(raw))
		}
	}
}
func containsNotificationJSON(raw []byte, word string) bool {
	for i := 0; i+len(word) <= len(raw); i++ {
		if string(raw[i:i+len(word)]) == word {
			return true
		}
	}
	return false
}

func TestNotificationReplyRetryDoesNotDuplicate(t *testing.T) {
	now := notificationFixtureTime(100, 0)
	store := &fakeActivityStore{comments: []activityCommentDocument{{ID: "root", ItemType: "comment", ObjectType: "requirement", ObjectID: "r", Author: activityEventActor{ID: "other", Type: "user"}, CreatedAt: now, OccurredAt: now}}}
	l := newTestActivityLogic(store, "me", now)
	req := &types.CreateActivityReplyRequest{Content: "确认按此方案推进", ContentFormat: "markdown", ClientRequestID: "client-key-0001"}
	one, err := l.CreateReply("comment", "root", req)
	if err != nil {
		t.Fatal(err)
	}
	two, err := l.CreateReply("comment", "root", req)
	if err != nil || one.ID != two.ID || len(store.inserted) != 1 {
		t.Fatalf("%+v %+v %v inserts=%d", one, two, err, len(store.inserted))
	}
	req.Content = "不同的内容"
	if _, err = l.CreateReply("comment", "root", req); err != ErrActivityConflict {
		t.Fatal(err)
	}
}

func TestNotificationReplyRejectsOtherThreadsAndSpoofedAuthors(t *testing.T) {
	now := notificationFixtureTime(100, 0)
	store := &fakeActivityStore{comments: []activityCommentDocument{
		{ID: "root", ItemType: "comment", ObjectType: "requirement", ObjectID: "r", Author: activityEventActor{ID: "other", Type: "user"}},
		{ID: "another", ItemType: "comment", ObjectType: "requirement", ObjectID: "r", Author: activityEventActor{ID: "other", Type: "user"}},
		{ID: "outside", ItemType: "comment", ObjectType: "requirement", ObjectID: "x", Author: activityEventActor{ID: "other", Type: "user"}},
	}}
	l := newTestActivityLogic(store, "me", now)
	group := notifications.Group{ObjectType: "requirement", ObjectID: "r", RootID: "root", Category: "collaboration"}
	for _, id := range []string{"another", "outside"} {
		if _, err := l.ReplyToNotification(group, "comment", id, &types.CreateActivityReplyRequest{Content: "reply"}); err != ErrActivityForbidden {
			t.Fatal(id, err)
		}
	}
	if _, err := l.ReplyToNotification(group, "comment", "root", &types.CreateActivityReplyRequest{Content: "reply", UserType: "system"}); err != ErrActivityForbidden {
		t.Fatal(err)
	}
	if len(store.inserted) != 0 {
		t.Fatal("unauthorized reply was persisted")
	}
}
