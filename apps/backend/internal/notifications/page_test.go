package notifications

import "testing"

func TestNotificationSnapshotPageKeepsOffsetsAndRechecksContent(t *testing.T) {
	saved := []Group{{ID: "revoked", Version: "1"}, {ID: "edited", Version: "1", Preview: "old"}, {ID: "new-event", Version: "1"}, {ID: "fourth", Version: "1"}}
	live := []Group{{ID: "edited", Version: "1", Preview: "corrected"}, {ID: "new-event", Version: "2"}, {ID: "fourth", Version: "1"}}
	page, total, next, err := SnapshotPage(saved, live, 0, 2)
	if err != nil || total != 2 || next != 2 || len(page) != 1 || page[0].Preview != "corrected" {
		t.Fatal(page, total, next, err)
	}
	page, _, next, err = SnapshotPage(saved, live, next, 2)
	if err != nil || next != 0 || len(page) != 1 || page[0].ID != "fourth" {
		t.Fatal(page, next, err)
	}
	if _, _, _, err = SnapshotPage(saved, live, -1, 2); err == nil {
		t.Fatal("negative cursor accepted")
	}
}
