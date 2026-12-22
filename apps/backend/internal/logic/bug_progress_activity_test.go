package logic

import (
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
)

func TestBugProgressActivityBSONToTimeline(t *testing.T) {
	raw, err := bson.Marshal(bson.M{"id": "comment-1", "object_type": "bug", "object_id": "bug-1", "item_type": "comment", "created_at": time.Now(),
		"origin": bson.M{"type": "bug_progress", "ref_id": "intent-1"}, "bug_progress": bson.M{"next_handler_user_ids": bson.A{"user-1", "user-2"}, "action_text": "立即修复并关闭", "urgency": "RED"}})
	if err != nil {
		t.Fatal(err)
	}
	var doc activityCommentDocument
	if err := bson.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	item := commentDocumentToTimelineItem(doc, "watcher")
	encoded, _ := json.Marshal(item)
	var wire struct {
		BugProgress *types.BugProgressActivityData `json:"bugProgress"`
	}
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.BugProgress == nil || len(wire.BugProgress.NextHandlerUserIDs) != 2 || wire.BugProgress.ActionText != "立即修复并关闭" {
		t.Fatalf("wire=%s", encoded)
	}
	if isTaskProgressComment(doc) {
		t.Fatal("Bug replies must not enter old task calculation")
	}
}
