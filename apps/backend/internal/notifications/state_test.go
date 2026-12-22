package notifications

import "testing"

func TestReadingAndArchiveAreIndependent(t *testing.T) {
	g := Group{ID: "g", Version: "002", UnreadVersion: "001"}
	s, err := Apply(State{}, g, Target{ID: "g", Version: "002"}, "archive", "op")
	if err != nil || !g.WithState(s).Archived || !g.WithState(s).Unread {
		t.Fatalf("archive must preserve unread: %+v %v", s, err)
	}
	s, err = Apply(s, g, Target{ID: "g", Version: "002", Revision: 1}, "read", "read")
	if err != nil || g.WithState(s).Unread || !g.WithState(s).Archived {
		t.Fatal(s, err)
	}
}
func TestNewArrivalCannotBeReadOrArchivedByOldSnapshot(t *testing.T) {
	g := Group{ID: "g", Version: "003", UnreadVersion: "003"}
	s, err := Apply(State{}, g, Target{ID: "g", Version: "002"}, "read", "op")
	if err != nil || !g.WithState(s).Unread {
		t.Fatal(s, err)
	}
	if _, err = Apply(s, g, Target{ID: "g", Version: "002", Revision: 1}, "archive", "next"); err != ErrConflict {
		t.Fatal(err)
	}
	s.ArchiveThrough = "002"
	if g.WithState(s).Archived {
		t.Fatal("new arrival must reopen")
	}
}
func TestManualUnreadRejectsLateReadAndUndoRejectsNewVersion(t *testing.T) {
	g := Group{ID: "g", Version: "002"}
	s, err := Apply(State{}, g, Target{ID: "g", Version: "002"}, "unread", "op")
	if err != nil || !g.WithState(s).Unread {
		t.Fatal(s, err)
	}
	if _, err = Apply(s, g, Target{ID: "g", Version: "002"}, "read", "late"); err != ErrConflict {
		t.Fatal(err)
	}
	g.Version = "003"
	if _, err = Undo(s, g, "op"); err != ErrConflict {
		t.Fatal(err)
	}
}
func TestUndoAndIdempotentAction(t *testing.T) {
	g := Group{ID: "g", Version: "002", UnreadVersion: "002"}
	target := Target{ID: "g", Version: "002"}
	s, err := Apply(State{}, g, target, "read", "op")
	retry, err2 := Apply(s, g, target, "read", "op")
	if err != nil || err2 != nil || retry.Revision != s.Revision {
		t.Fatal(s, retry, err, err2)
	}
	if _, err := Apply(s, g, target, "archive", "op"); err != ErrConflict {
		t.Fatal("key reuse accepted")
	}
	restored, err := Undo(s, g, "op")
	if err != nil || !g.WithState(restored).Unread || restored.Revision != 2 {
		t.Fatal(restored, err)
	}
}
