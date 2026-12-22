package handler

import (
	"testing"

	"gateai_aicp/apps/backend/internal/notifications"
)

func TestAnnouncementPublicIdentity(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	internal := "announcement:" + id
	for _, input := range []struct{ id, kind string }{{id, "announcement"}, {internal, "announcement"}, {internal, ""}} {
		got, err := notificationInternalID(input.id, input.kind)
		if err != nil || got != internal {
			t.Fatalf("%+v: got %q, %v", input, got, err)
		}
	}
	for _, input := range []struct{ id, kind string }{{"invalid", "announcement"}, {"announcement:invalid", ""}, {"00000000-0000-0000-0000-000000000000", "announcement"}, {internal, "activity"}, {internal, "task_urge"}, {"task_urge:" + id, "announcement"}} {
		if _, err := notificationInternalID(input.id, input.kind); err == nil {
			t.Fatalf("accepted invalid identity %+v", input)
		}
	}
	groups := []notifications.Group{{ID: internal, Kind: "announcement", Revision: 4, Unread: false, Archived: true}}
	public := notificationPublicGroups(groups)
	if public[0].ID != id || public[0].Kind != "announcement" || public[0].Revision != 4 || public[0].Unread || !public[0].Archived || groups[0].ID != internal {
		t.Fatalf("public conversion changed state or snapshot identity: %+v %+v", public, groups)
	}
}
