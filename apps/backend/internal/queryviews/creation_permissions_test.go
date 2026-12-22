package queryviews

import "testing"

func TestCreationRolesDoNotChangeMaintenance(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		actor                Actor
		root, view, maintain bool
	}{
		{"system", Actor{Admin: true}, true, true, true},
		{"space-admin", Actor{ManagedSpaces: []string{"s"}}, true, true, true},
		{"pmo", Actor{PMOSpaces: []string{"s"}, Managed: []string{"b"}}, false, true, true},
		{"member", Actor{ID: "member"}, false, false, false},
		{"foreign-admin", Actor{ManagedSpaces: []string{"other"}}, false, false, false},
		{"foreign-pmo", Actor{PMOSpaces: []string{"other"}}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			folder := Folder{ID: "f", SpaceID: "s", BusinessID: "b", Scope: "space"}
			if CanCreateRootFolder(tc.actor, "s") != tc.root || CanCreateSpaceView(tc.actor, "s") != tc.view || CanMaintainFolder(tc.actor, folder) != tc.maintain {
				t.Fatal("role boundary mismatch")
			}
			if (ValidateViewCreation(tc.actor, "space", "s", folder) == nil) != tc.view {
				t.Fatal("space view boundary mismatch")
			}
			folder.Scope = "personal"
			if ValidateViewCreation(tc.actor, "space", "s", folder) == nil {
				t.Fatal("space view in personal folder allowed")
			}
			if ValidateViewCreation(tc.actor, "personal", "s", folder) != nil {
				t.Fatal("personal creation rule changed")
			}
		})
	}
}
