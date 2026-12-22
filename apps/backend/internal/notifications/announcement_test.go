package notifications

import (
	"net/url"
	"testing"
)

func TestWithdrawnAnnouncementState(t *testing.T) {
	g := Group{ID: "announcement:x", Kind: "announcement", AnnouncementStatus: "withdrawn", Version: "1", UnreadVersion: "1"}
	state := State{Value: Value{ManualUnread: true, ArchiveThrough: "1"}}
	got := g.WithState(state)
	if got.Unread || !got.Archived {
		t.Fatal(got)
	}
	for _, action := range []string{"read", "unread"} {
		if _, e := Apply(state, g, g.Target(), action, "op"); e == nil {
			t.Fatal(action)
		}
	}
	archived, e := Apply(state, g, g.Target(), "restore", "op")
	if e != nil || archived.ArchiveThrough != "" {
		t.Fatal(e)
	}
	if _, e = Undo(archived, g, "op"); e != nil {
		t.Fatal(e)
	}
	state.Operation = "read-op"
	state.OperationVersion = "1"
	state.Action = "read"
	if _, e = Undo(state, g, "read-op"); e == nil {
		t.Fatal("undo read after withdrawal")
	}
}
func TestAnnouncementTypeFilter(t *testing.T) {
	f, e := ParseFilters(url.Values{"announcementTypes": {"release"}})
	if e != nil {
		t.Fatal(e)
	}
	rows, c := f.Apply([]Group{{ID: "a", Kind: "announcement", Category: "system", AnnouncementType: "release"}, {ID: "b", Category: "system", AnnouncementType: "product"}, {ID: "c", Category: "collaboration"}}, nil)
	if len(rows) != 1 || rows[0].ID != "a" || c["all"] != 1 {
		t.Fatal(rows, c)
	}
	if _, e = ParseFilters(url.Values{"announcementTypes": {"unknown"}}); e == nil {
		t.Fatal("unknown type")
	}
}
