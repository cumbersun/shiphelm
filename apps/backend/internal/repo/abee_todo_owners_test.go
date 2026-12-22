package repo

import (
	"reflect"
	"testing"
)

func TestAbeeTodoOwnerSetPreservesLegacyAndRejectsIncompleteIdentity(t *testing.T) {
	old := AbeeTodoItem{AssigneeOpenID: "ou_a"}
	if !reflect.DeepEqual(old.OwnerIDs(), []string{"ou_a"}) {
		t.Fatal("legacy owner lost")
	}
	shared := AbeeTodoItem{AssigneeOpenID: "ou_a", AssigneeOpenIDs: AbeeTodoOwners{"ou_b", "ou_a"}}
	if !reflect.DeepEqual(shared.OwnerIDs(), []string{"ou_a", "ou_b"}) || !shared.HasOwner("ou_b") || shared.HasOwner("ou_cc") {
		t.Fatal("wrong shared owners")
	}
	if SameAbeeTodoOwners(old, shared) {
		t.Fatal("new co-owner must invalidate old review")
	}
	shared.AssigneeOpenIDs = AbeeTodoOwners{"ou_b"}
	if shared.OwnerIDs() != nil {
		t.Fatal("contradictory primary must not be silently repaired")
	}
}

func TestAbeeTodoOwnersDatabaseRoundTrip(t *testing.T) {
	original := AbeeTodoOwners{"ou_a", "ou_b"}
	wire, err := original.Value()
	if err != nil {
		t.Fatal(err)
	}
	var got AbeeTodoOwners
	if err := got.Scan(wire); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(original, got) {
		t.Fatal("owners lost in persistence")
	}
	for _, bad := range []any{`{"owner":"ou_a"}`, `[42]`, 42} {
		if got.Scan(bad) == nil {
			t.Fatal("bad persisted owner set accepted")
		}
	}
}

func TestSharedTodoContinuityDigestBindsAllOwners(t *testing.T) {
	a := AbeeTodoItem{AssigneeOpenID: "ou_a", AssigneeOpenIDs: AbeeTodoOwners{"ou_a", "ou_b"}}
	b := a
	b.AssigneeOpenIDs = AbeeTodoOwners{"ou_a", "ou_c"}
	if abeeTodoActionDigest(a) == abeeTodoActionDigest(b) {
		t.Fatal("co-owner change lost in continuity digest")
	}
	b.AssigneeOpenIDs = AbeeTodoOwners{"ou_b", "ou_a"}
	if abeeTodoActionDigest(a) != abeeTodoActionDigest(b) {
		t.Fatal("owner ordering changed action identity")
	}
	a.AssigneeOpenIDs = nil
	b.AssigneeOpenIDs = AbeeTodoOwners{"ou_a"}
	if abeeTodoActionDigest(a) != abeeTodoActionDigest(b) {
		t.Fatal("single owner legacy receipt changed")
	}
}
