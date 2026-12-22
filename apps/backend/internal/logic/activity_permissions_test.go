package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestActivityFieldVisibleForTimelineDeniesPRDFields(t *testing.T) {
	hidden := []struct {
		objectType string
		field      string
	}{
		{"requirement", "watchers"},
		{"requirement", "proposer_user_id"},
		{"requirement", "business_id"},
		{"requirement", "project_id"},
		{"requirement", "tags"},
		{"task", "iteration"},
		{"task", "project"},
		{"project", "business_id"},
		{"project", "project_type"},
		{"project", "watchers"},
		{"bug", "watchers"},
	}
	for _, tc := range hidden {
		if activityFieldVisibleForTimeline(tc.objectType, tc.field) {
			t.Fatalf("%s.%s should be hidden from the timeline", tc.objectType, tc.field)
		}
	}
	if !activityFieldVisibleForTimeline("requirement", "status") {
		t.Fatal("requirement.status must remain visible")
	}
	if !activityFieldVisibleForTimeline("requirement", "creator") {
		t.Fatal("requirement.creator must remain visible")
	}
	if !activityFieldVisibleForTimeline("bug", "severity") {
		t.Fatal("bug.severity must remain visible")
	}
}

func TestActivityEventVisibleForRequirementTimelineHidesRelatedWorkStatus(t *testing.T) {
	hidden := []string{
		"requirement_node_started",
		"requirement_task_status_changed",
		"requirement_bug_status_changed",
		"requirement_task_linked",
		"requirement_bug_linked",
		"task_status_changed",
		"bug_status_changed",
	}
	for _, eventType := range hidden {
		if activityEventVisibleForTimeline("requirement", eventType) {
			t.Fatalf("%s should be hidden from the requirement timeline", eventType)
		}
	}
	for _, eventType := range []string{"requirement_status_changed", "requirement_creator_changed", "requirement_node_completed", "requirement_node_reopened"} {
		if !activityEventVisibleForTimeline("requirement", eventType) {
			t.Fatalf("%s should remain visible in the requirement timeline", eventType)
		}
	}
	if !activityEventVisibleForTimeline("task", "task_status_changed") {
		t.Fatal("task status must remain visible in the task timeline")
	}
	if !activityEventVisibleForTimeline("bug", "bug_status_changed") {
		t.Fatal("bug status must remain visible in the bug timeline")
	}
}

func TestSanitizeActivityDetailForObjectDropsDeniedAndInvisibleFields(t *testing.T) {
	hidden := false
	detail, visible := sanitizeActivityDetailForObject("requirement", &ActivityEventDetailInput{Changes: []ActivityFieldChange{
		{Field: "watchers", OldValue: "a", NewValue: "b"},
		{Field: "status", OldValue: "draft", NewValue: "doing", Visible: visibleChange(true)},
		{Field: "priority", OldValue: "P1", NewValue: "P0", Visible: &hidden},
	}})
	if !visible {
		t.Fatal("expected remaining visible changes")
	}
	if len(detail.Changes) != 1 || detail.Changes[0].Field != "status" {
		t.Fatalf("changes = %#v", detail.Changes)
	}
}

func TestApplyActivityEventViewerFilterHidesDeniedOnlyEvents(t *testing.T) {
	_, _, visible := applyActivityEventViewerFilter("bug", "bug_watchers_changed", "x", &ActivityEventDetailInput{Changes: []ActivityFieldChange{
		{Field: "watchers", OldValue: "a", NewValue: "b"},
	}})
	if visible {
		t.Fatal("denied-only event must be hidden")
	}
}

func TestResolveActivityTimelinePermissionsFollowsObjectAccess(t *testing.T) {
	denied := resolveActivityTimelinePermissions(false)
	if denied.CanView || denied.CanComment || denied.CanViewSystemEvents {
		t.Fatalf("denied permissions = %#v", denied)
	}
	allowed := resolveActivityTimelinePermissions(true)
	if !allowed.CanView || !allowed.CanComment || !allowed.CanCreateTopic || !allowed.CanReply || !allowed.CanMention || !allowed.CanViewSystemEvents {
		t.Fatalf("allowed permissions = %#v", allowed)
	}
}

func TestCommentItemPermissionsAuthorCanEditAndDelete(t *testing.T) {
	own := itemPermissions("author-1", "author-1", true, false)
	if !own.CanReply || !own.CanEdit || !own.CanDelete {
		t.Fatalf("author comment permissions = %#v", own)
	}
	other := itemPermissions("author-1", "other-1", true, false)
	if !other.CanReply || other.CanEdit || other.CanDelete {
		t.Fatalf("other comment permissions = %#v", other)
	}
	deleted := itemPermissions("author-1", "author-1", true, true)
	if !deleted.CanReply || deleted.CanEdit || deleted.CanDelete {
		t.Fatalf("deleted comment permissions = %#v", deleted)
	}
}

func TestReplyItemPermissionsAuthorCanReply(t *testing.T) {
	own := replyItemPermissions("author-1", "author-1", false)
	if !own.CanReply || !own.CanEdit || !own.CanDelete {
		t.Fatalf("author reply permissions = %#v", own)
	}
	other := replyItemPermissions("author-1", "other-1", false)
	if !other.CanReply || other.CanEdit || other.CanDelete {
		t.Fatalf("other reply permissions = %#v", other)
	}
	anon := replyItemPermissions("author-1", "", false)
	if anon.CanReply || anon.CanEdit || anon.CanDelete {
		t.Fatalf("anonymous reply permissions = %#v", anon)
	}
}

func TestSystemEventItemPermissionsNeverAllowMutation(t *testing.T) {
	got := systemEventItemPermissions(true)
	if !got.CanReply || got.CanEdit || got.CanDelete {
		t.Fatalf("system event permissions = %#v", got)
	}
	_ = types.ActivityItemTypeSystemEvent
}
