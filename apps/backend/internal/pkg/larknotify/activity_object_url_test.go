package larknotify

import (
	"testing"

	"gateai_aicp/apps/backend/internal/config"
)

func testActivityURLConfig() *config.Config {
	cfg := &config.Config{}
	cfg.LarkNotify.BoardBaseURL = "https://board-dev.example.com"
	return cfg
}

func TestActivityObjectURL_Bug(t *testing.T) {
	t.Parallel()
	got := ActivityObjectURL(testActivityURLConfig(), ActivityObjectLink{
		ObjectType: "bug",
		ObjectID:   "bug-1",
		SpaceID:    "space-1",
	})
	want := "https://board-dev.example.com/project-space/bugs/bug-1?spaceId=space-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityObjectURL_Feedback(t *testing.T) {
	got := ActivityObjectURL(testActivityURLConfig(), ActivityObjectLink{ObjectType: "feedback", ObjectID: "feedback/a", SpaceID: "space a"})
	want := "https://board-dev.example.com/project-space/feedbacks/feedback%2Fa?spaceId=space+a"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	for _, link := range []ActivityObjectLink{{ObjectType: "feedback", ObjectID: "feedback-1"}, {ObjectType: "feedback", SpaceID: "space-1"}} {
		if ActivityObjectURL(testActivityURLConfig(), link) != "" {
			t.Fatal("feedback needs object and authorized space")
		}
	}
}

func TestActivityObjectURL_Requirement(t *testing.T) {
	t.Parallel()
	got := ActivityObjectURL(testActivityURLConfig(), ActivityObjectLink{
		ObjectType: "requirement",
		ObjectID:   "req-1",
		SpaceID:    "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	})
	want := "https://board-dev.example.com/project-space/requirements-v2?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc&viewId=requirements_system_mine_created&previewRequirementId=req-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityObjectURL_Task(t *testing.T) {
	t.Parallel()
	got := ActivityObjectURL(testActivityURLConfig(), ActivityObjectLink{
		ObjectType:    "task",
		ObjectID:      "wi-1",
		SpaceID:       "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
		RequirementID: "6489da2f-d8fa-4515-b0f3-a633c328b509",
		WorkItemID:    "1a94484a-3eb2-4581-bc46-558a281c21a1",
	})
	want := "https://board-dev.example.com/project-space/requirements-v2?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc&viewId=requirements_system_mine_created&previewRequirementId=6489da2f-d8fa-4515-b0f3-a633c328b509&workItemId=1a94484a-3eb2-4581-bc46-558a281c21a1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityObjectURL_TaskMissingRequirement(t *testing.T) {
	t.Parallel()
	got := ActivityObjectURL(testActivityURLConfig(), ActivityObjectLink{
		ObjectType: "task",
		ObjectID:   "wi-1",
		SpaceID:    "space-1",
	})
	if got != "" {
		t.Fatalf("expected empty URL without requirement id, got %q", got)
	}
}

func TestActivityObjectURL_EmptyBase(t *testing.T) {
	t.Parallel()
	if ActivityObjectURL(&config.Config{}, ActivityObjectLink{ObjectType: "bug", ObjectID: "bug-1"}) != "" {
		t.Fatal()
	}
	if ActivityObjectURL(nil, ActivityObjectLink{ObjectType: "requirement", ObjectID: "req-1"}) != "" {
		t.Fatal()
	}
}

func TestAppendActivityItemAnchor_Comment(t *testing.T) {
	t.Parallel()
	base := "https://board-dev.example.com/project-space/bugs/bug-1?spaceId=space-1"
	got := AppendActivityItemAnchor(base, ActivityItemAnchor{
		ItemType: "comment",
		ItemID:   "comment-1",
	})
	want := "https://board-dev.example.com/project-space/bugs/bug-1?activityItemId=comment-1&activityItemType=comment&spaceId=space-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestAppendActivityItemAnchor_Reply(t *testing.T) {
	t.Parallel()
	base := "https://board-dev.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-1"
	got := AppendActivityItemAnchor(base, ActivityItemAnchor{
		ItemType:       "reply",
		ItemID:         "reply-1",
		ParentItemType: "comment",
		ParentItemID:   "comment-1",
	})
	want := "https://board-dev.example.com/project-space/requirements-v2?activityItemId=reply-1&activityItemType=reply&activityParentItemId=comment-1&activityParentItemType=comment&previewRequirementId=req-1&spaceId=space-1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
