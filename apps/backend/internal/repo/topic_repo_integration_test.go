package repo

import (
	"context"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
)

// TestTopicReposIntegration exercises the Mongo topic repos against a live MongoDB.
// Run with: TOPIC_MONGO_TEST=1 MONGODB_URI=mongodb://localhost:27017 go test ./internal/repo/ -run TopicReposIntegration -v
func TestTopicReposIntegration(t *testing.T) {
	if os.Getenv("TOPIC_MONGO_TEST") != "1" {
		t.Skip("set TOPIC_MONGO_TEST=1 to run the live MongoDB integration test")
	}
	uri := os.Getenv("MONGODB_URI")
	if uri == "" {
		uri = "mongodb://localhost:27017"
	}
	ctx := context.Background()
	client, db, err := mongox.Connect(ctx, config.MongoConf{URI: uri, Database: "aicp_topic_test"})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer client.Disconnect(ctx)
	_ = db.Drop(ctx)
	if err := mongox.EnsureIndexes(ctx, db); err != nil {
		t.Fatalf("indexes: %v", err)
	}

	rooms := NewMongoTopicRoomRepository(db)
	threads := NewMongoTopicThreadRepository(db)
	msgs := NewMongoTopicMessageRepository(db)

	// Room
	room, err := rooms.Create(ctx, mtopic.Room{RoomID: "rm_1", Name: "测试频道", OwnerID: "u1", DefaultMode: "smart"})
	if err != nil {
		t.Fatalf("create room: %v", err)
	}
	list, err := rooms.ListByUser(ctx, "u1")
	if err != nil || len(list) != 1 {
		t.Fatalf("list rooms: %v len=%d", err, len(list))
	}

	// Thread
	thr, err := threads.Create(ctx, mtopic.Thread{TopicID: "top_1", RoomID: room.RoomID, Title: "话题", Provider: "claude"})
	if err != nil {
		t.Fatalf("create thread: %v", err)
	}

	// Top-level messages (parentMessageId = nil) + a thread reply
	for i := 0; i < 3; i++ {
		_, err := msgs.Insert(ctx, mtopic.Message{
			MessageID: "msg_top_" + string(rune('a'+i)), TopicID: thr.TopicID, RoomID: room.RoomID,
			Role: mtopic.RoleUser, Content: "top", Status: mtopic.MsgCompleted, ParentMessageID: nil,
		})
		if err != nil {
			t.Fatalf("insert top msg: %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	parent := "msg_top_a"
	if _, err := msgs.Insert(ctx, mtopic.Message{
		MessageID: "msg_reply_1", TopicID: thr.TopicID, RoomID: room.RoomID,
		Role: mtopic.RoleAgent, Content: "reply", Status: mtopic.MsgCompleted, ParentMessageID: &parent,
	}); err != nil {
		t.Fatalf("insert reply: %v", err)
	}

	// Main stream must EXCLUDE the thread reply (parentMessageId:null semantics).
	top, err := msgs.ListByTopic(ctx, thr.TopicID, 50, "")
	if err != nil {
		t.Fatalf("list by topic: %v", err)
	}
	if len(top) != 3 {
		t.Fatalf("expected 3 top-level messages (replies excluded), got %d", len(top))
	}
	// Ascending order by createdAt
	if top[0].MessageID != "msg_top_a" || top[2].MessageID != "msg_top_c" {
		t.Fatalf("order wrong: %s..%s", top[0].MessageID, top[2].MessageID)
	}

	// Thread replies query
	replies, err := msgs.ListThread(ctx, parent)
	if err != nil || len(replies) != 1 {
		t.Fatalf("list thread: %v len=%d", err, len(replies))
	}

	// Cursor pagination: before the 3rd → returns first 2
	page, err := msgs.ListByTopic(ctx, thr.TopicID, 50, "msg_top_c")
	if err != nil || len(page) != 2 {
		t.Fatalf("cursor page: %v len=%d", err, len(page))
	}

	// Reactions toggle
	react, err := msgs.ToggleReaction(ctx, "msg_top_a", "👍", "u1")
	if err != nil || len(react) != 1 || len(react[0].UserIDs) != 1 {
		t.Fatalf("toggle add: %v %+v", err, react)
	}
	react, err = msgs.ToggleReaction(ctx, "msg_top_a", "👍", "u1")
	if err != nil || len(react) != 0 {
		t.Fatalf("toggle remove should clear emoji: %v %+v", err, react)
	}

	// Reply meta bump
	rc, _, err := msgs.BumpReplyMeta(ctx, parent)
	if err != nil || rc != 1 {
		t.Fatalf("bump reply meta: %v rc=%d", err, rc)
	}

	// Delta append
	if err := msgs.AppendDelta(ctx, "msg_top_b", "hello "); err != nil {
		t.Fatalf("delta1: %v", err)
	}
	if err := msgs.AppendDelta(ctx, "msg_top_b", "world"); err != nil {
		t.Fatalf("delta2: %v", err)
	}
	got, _ := msgs.Get(ctx, "msg_top_b")
	if got.Content != "tophello world" {
		t.Fatalf("append delta content = %q", got.Content)
	}

	_ = db.Drop(ctx)
}
