package auto

import (
	"context"
	"reflect"
	"testing"

	"gateai_aicp/apps/event-consumer/internal/builder"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestBuildActivityResolvesRequirementSpaceID(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:activity-space-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get test db connection: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec(`CREATE TABLE requirements (id TEXT PRIMARY KEY, project_id TEXT, deleted_at DATETIME)`).Error; err != nil {
		t.Fatalf("create requirements table: %v", err)
	}
	if err := db.Exec(`CREATE TABLE projects (id TEXT PRIMARY KEY, space_id TEXT, deleted_at DATETIME)`).Error; err != nil {
		t.Fatalf("create projects table: %v", err)
	}
	if err := db.Exec(`INSERT INTO projects (id, space_id) VALUES ('project-1', 'space-1')`).Error; err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if err := db.Exec(`INSERT INTO requirements (id, project_id) VALUES ('req-1', 'project-1')`).Error; err != nil {
		t.Fatalf("insert requirement: %v", err)
	}

	got, err := buildActivity(context.Background(), builder.NewBuilderContext(db), "comment-1", "", map[string]any{
		"_requestBody":  `{"objectType":"requirement","objectId":"req-1"}`,
		"_responseBody": `{"data":{"item":{"id":"comment-1","itemType":"comment","objectType":"requirement","objectId":"req-1"}}}`,
		"_resource":     "activity_comment",
	})
	if err != nil {
		t.Fatalf("buildActivity() error = %v", err)
	}
	if got["spaceId"] != "space-1" {
		t.Fatalf("spaceId = %#v, want space-1", got["spaceId"])
	}
}

func TestBuildActivityUsesLifecycleResponseItem(t *testing.T) {
	got, err := buildActivity(context.Background(), builder.NewBuilderContext(nil), "comment-1", "", map[string]any{
		"_requestBody":  `{"objectType":"requirement","objectId":"req-1"}`,
		"_responseBody": `{"code":201,"data":{"item":{"id":"comment-1","itemType":"comment","objectType":"requirement","objectId":"req-1","content":{"format":"markdown","raw":"hello"}}}}`,
		"_resource":     "activity_comment",
	})
	if err != nil {
		t.Fatalf("buildActivity() error = %v", err)
	}
	if got["id"] != "comment-1" || got["itemType"] != "comment" || got["objectType"] != "requirement" || got["objectId"] != "req-1" {
		t.Fatalf("activity identity = %#v", got)
	}
	if !reflect.DeepEqual(got["content"], map[string]any{"format": "markdown", "raw": "hello"}) {
		t.Fatalf("content = %#v", got["content"])
	}
}

func TestBuildActivityUsesReplyResponseAndRequestFallback(t *testing.T) {
	got, err := buildActivity(context.Background(), builder.NewBuilderContext(nil), "reply-1", "", map[string]any{
		"_requestBody":  `{"objectType":"bug","objectId":"bug-1"}`,
		"_responseBody": `{"data":{"reply":{"id":"reply-1","parentItemType":"topic","parentItemId":"topic-1"}}}`,
		"_resource":     "activity_reply",
	})
	if err != nil {
		t.Fatalf("buildActivity() error = %v", err)
	}
	if got["id"] != "reply-1" || got["itemType"] != "reply" || got["objectType"] != "bug" || got["objectId"] != "bug-1" {
		t.Fatalf("reply identity = %#v", got)
	}
	if got["parentItemType"] != "topic" || got["parentItemId"] != "topic-1" {
		t.Fatalf("reply parent = %#v", got)
	}
}

func TestBuildActivityResolvesBugSpaceIDForReplyEvents(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:activity-bug-space-test?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get test db connection: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.Exec(`CREATE TABLE bugs (id TEXT PRIMARY KEY, project_id TEXT, space_id TEXT, deleted_at DATETIME)`).Error; err != nil {
		t.Fatalf("create bugs table: %v", err)
	}
	if err := db.Exec(`CREATE TABLE projects (id TEXT PRIMARY KEY, space_id TEXT, deleted_at DATETIME)`).Error; err != nil {
		t.Fatalf("create projects table: %v", err)
	}
	if err := db.Exec(`INSERT INTO projects (id, space_id) VALUES ('project-1', 'project-space')`).Error; err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if err := db.Exec(`INSERT INTO bugs (id, project_id, space_id) VALUES ('bug-1', 'project-1', 'bug-space')`).Error; err != nil {
		t.Fatalf("insert bug: %v", err)
	}

	for _, response := range []string{
		`{"data":{"reply":{"id":"reply-1","itemType":"reply","objectType":"bug","objectId":"bug-1"}}}`,
		`{"data":{"id":"reply-1","itemType":"reply","objectType":"bug","objectId":"bug-1","deletedAt":"2026-10-09T00:00:00Z"}}`,
	} {
		got, err := buildActivity(context.Background(), builder.NewBuilderContext(db), "reply-1", "", map[string]any{
			"_responseBody": response,
			"_resource":     "activity_reply",
		})
		if err != nil {
			t.Fatalf("buildActivity() error = %v", err)
		}
		if got["spaceId"] != "bug-space" {
			t.Fatalf("spaceId = %#v, want bug-space", got["spaceId"])
		}
	}
}

func TestBuildActivityMarksDeletedItems(t *testing.T) {
	got, err := buildActivity(context.Background(), builder.NewBuilderContext(nil), "comment-1", "", map[string]any{
		"_requestBody":  `{"objectType":"requirement","objectId":"req-1"}`,
		"_responseBody": `{"data":{"id":"comment-1","deletedAt":"2026-08-27T10:00:00Z"}}`,
		"_resource":     "activity_comment",
	})
	if err != nil {
		t.Fatalf("buildActivity() error = %v", err)
	}
	if got["deleted"] != true {
		t.Fatalf("deleted = %#v", got["deleted"])
	}
}
