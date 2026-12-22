package repo

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestDiffBusinessBindingsOnlyChangesRealDifferences(t *testing.T) {
	existing := []bugpActiveBindingRow{
		{ID: "keep", BusinessID: "business-1", PermissionGroupID: sql.NullString{String: "permission-1", Valid: true}},
		{ID: "change", BusinessID: "business-2", PermissionGroupID: sql.NullString{String: "permission-old", Valid: true}},
		{ID: "remove", BusinessID: "business-3"},
	}
	desired := map[string]string{
		"business-1": "permission-1",
		"business-2": "permission-new",
		"business-4": "",
	}

	deleteIDs, inserts := diffBusinessBindings(existing, desired, []string{"business-1", "business-2", "business-4"})
	if !reflect.DeepEqual(deleteIDs, []string{"change", "remove"}) {
		t.Fatalf("delete IDs = %#v", deleteIDs)
	}
	wantInserts := []UserGroupBusinessBinding{
		{BusinessID: "business-2", PermissionGroupID: "permission-new"},
		{BusinessID: "business-4", PermissionGroupID: ""},
	}
	if !reflect.DeepEqual(inserts, wantInserts) {
		t.Fatalf("inserts = %#v", inserts)
	}
}

func TestDiffBusinessBindingsRemovesDuplicateActiveRows(t *testing.T) {
	existing := []bugpActiveBindingRow{
		{ID: "keep", BusinessID: "business-1"},
		{ID: "duplicate", BusinessID: "business-1"},
	}
	deleteIDs, inserts := diffBusinessBindings(existing, map[string]string{"business-1": ""}, []string{"business-1"})
	if !reflect.DeepEqual(deleteIDs, []string{"duplicate"}) || len(inserts) != 0 {
		t.Fatalf("delete IDs/inserts = %#v/%#v", deleteIDs, inserts)
	}
}
