package handler

import (
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/logic/workbench"
)

func mentionPageFixture() ([]workbench.MentionDTO, []logic.ActivityMentionInboxItem, map[string]bool) {
	base := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	pg := []workbench.MentionDTO{
		{ID: "pg-human", RequirementID: "req-1", Author: workbench.MentionAuthorDTO{ID: "user-1", Name: "Alice"}, At: base.Add(-1 * time.Minute).Format(time.RFC3339), Read: false},
	}
	activity := []logic.ActivityMentionInboxItem{
		{ID: "act-abee-1", ObjectType: "task", ObjectID: "task-1", AuthorID: "abee", AuthorName: "Abee", OccurredAt: base, Read: false},
		{ID: "act-human", ObjectType: "task", ObjectID: "task-1", AuthorID: "user-2", AuthorName: "Bob", OccurredAt: base.Add(-2 * time.Minute), Read: true},
		{ID: "act-abee-2", ObjectType: "task", ObjectID: "task-1", AuthorID: "abee", AuthorName: "Abee", OccurredAt: base.Add(-3 * time.Minute), Read: true},
		{ID: "act-hidden", ObjectType: "task", ObjectID: "task-hidden", AuthorID: "user-3", AuthorName: "Eve", OccurredAt: base.Add(-4 * time.Minute), Read: false},
		{ID: "pg-human", ObjectType: "requirement", ObjectID: "req-1", AuthorID: "user-1", OccurredAt: base.Add(-1 * time.Minute)},
	}
	visible := map[string]bool{activityMentionObjectKey("task", "task-1"): true, activityMentionObjectKey("requirement", "req-1"): true}
	return pg, activity, visible
}

func pageIDs(page workbenchMentionPage) []string {
	ids := make([]string, 0, len(page.Postgres)+len(page.Activity))
	for _, entry := range page.order {
		ids = append(ids, entry)
	}
	return ids
}

func assertIDs(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("ids=%v want=%v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ids=%v want=%v", got, want)
		}
	}
}

func TestPageWorkbenchMentionsWithoutLimitReturnsAllVisibleNewestFirst(t *testing.T) {
	pg, activity, visible := mentionPageFixture()
	page := pageWorkbenchMentions(pg, activity, visible, workbenchMentionsQuery{})
	assertIDs(t, pageIDs(page), "act-abee-1", "pg-human", "act-human", "act-abee-2")
	if page.HasMore || page.NextCursor != "" {
		t.Fatalf("unpaged response should not continue: %#v", page)
	}
	if page.UnreadCount != 2 {
		t.Fatalf("unread=%d want 2 (hidden and duplicate items excluded)", page.UnreadCount)
	}
}

func TestPageWorkbenchMentionsWalksCursorPages(t *testing.T) {
	pg, activity, visible := mentionPageFixture()
	first := pageWorkbenchMentions(pg, activity, visible, workbenchMentionsQuery{Limit: 3})
	assertIDs(t, pageIDs(first), "act-abee-1", "pg-human", "act-human")
	if !first.HasMore || first.NextCursor == "" {
		t.Fatalf("first page should continue: %#v", first)
	}
	cursor, err := decodeWorkbenchMentionCursor(first.NextCursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	second := pageWorkbenchMentions(pg, activity, visible, workbenchMentionsQuery{Limit: 3, Cursor: cursor})
	assertIDs(t, pageIDs(second), "act-abee-2")
	if second.HasMore || second.NextCursor != "" {
		t.Fatalf("last page should stop: %#v", second)
	}
	if first.UnreadCount != 2 || second.UnreadCount != 2 {
		t.Fatalf("unread must stay global across pages: %d / %d", first.UnreadCount, second.UnreadCount)
	}
}

func TestPageWorkbenchMentionsFiltersByAuthorKeepingGlobalUnread(t *testing.T) {
	pg, activity, visible := mentionPageFixture()
	abee := pageWorkbenchMentions(pg, activity, visible, workbenchMentionsQuery{Author: workbenchMentionAuthorAbee})
	assertIDs(t, pageIDs(abee), "act-abee-1", "act-abee-2")
	reply := pageWorkbenchMentions(pg, activity, visible, workbenchMentionsQuery{Author: workbenchMentionAuthorReply})
	assertIDs(t, pageIDs(reply), "pg-human", "act-human")
	if abee.UnreadCount != 2 || reply.UnreadCount != 2 {
		t.Fatalf("unread must ignore the author filter: %d / %d", abee.UnreadCount, reply.UnreadCount)
	}
}

func TestPageWorkbenchMentionsBreaksTimestampTiesByID(t *testing.T) {
	at := time.Date(2026, 10, 30, 8, 0, 0, 0, time.UTC)
	activity := []logic.ActivityMentionInboxItem{
		{ID: "b", ObjectType: "task", ObjectID: "task-1", OccurredAt: at},
		{ID: "c", ObjectType: "task", ObjectID: "task-1", OccurredAt: at},
		{ID: "a", ObjectType: "task", ObjectID: "task-1", OccurredAt: at},
	}
	visible := map[string]bool{activityMentionObjectKey("task", "task-1"): true}
	first := pageWorkbenchMentions(nil, activity, visible, workbenchMentionsQuery{Limit: 2})
	assertIDs(t, pageIDs(first), "c", "b")
	cursor, err := decodeWorkbenchMentionCursor(first.NextCursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	second := pageWorkbenchMentions(nil, activity, visible, workbenchMentionsQuery{Limit: 2, Cursor: cursor})
	assertIDs(t, pageIDs(second), "a")
}

func TestParseWorkbenchMentionsQuery(t *testing.T) {
	query, err := parseWorkbenchMentionsQuery(httptest.NewRequest("GET", "/api/workbench/mentions", nil))
	if err != nil || query.Limit != 0 || query.Cursor != nil || query.Author != "" {
		t.Fatalf("empty query=%#v err=%v", query, err)
	}
	query, err = parseWorkbenchMentionsQuery(httptest.NewRequest("GET", "/api/workbench/mentions?limit=500&author=abee", nil))
	if err != nil || query.Limit != workbenchMentionsMaxLimit || query.Author != workbenchMentionAuthorAbee {
		t.Fatalf("clamped query=%#v err=%v", query, err)
	}
	for _, raw := range []string{"limit=-1", "limit=abc", "author=bot", "cursor=@@@", "cursor=" + encodeWorkbenchMentionCursor(time.Time{}, "")} {
		if _, err := parseWorkbenchMentionsQuery(httptest.NewRequest("GET", "/api/workbench/mentions?"+raw, nil)); err == nil {
			t.Fatalf("%s should be rejected", raw)
		}
	}
}
