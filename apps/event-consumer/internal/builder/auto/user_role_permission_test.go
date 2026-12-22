package auto

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestUserRolePermissionUserIDsUsesOnlyChangedUsers(t *testing.T) {
	got, err := userRolePermissionUserIDs([]any{
		map[string]any{"userId": "user-2", "systemAdmin": true},
		map[string]any{"userId": "user-1", "owner": false},
		map[string]any{"userId": "user-2", "systemAdmin": true},
	})
	if err != nil {
		t.Fatalf("userRolePermissionUserIDs() error = %v", err)
	}
	if !reflect.DeepEqual(got, []string{"user-2", "user-1"}) {
		t.Fatalf("user ids = %#v", got)
	}
}

func TestAssembleUserRolePermissionIncludesEmptyAssignmentsForRevocation(t *testing.T) {
	payload := assembleUserRolePermission(
		"change-1",
		"space-1",
		[]string{"user-1", "user-2"},
		[]userRolePermissionUserRow{
			{UserID: "user-1", UserKey: "Alice", Username: "Alice", Status: "ACTIVE"},
			{UserID: "user-2", UserKey: "Bob", Username: "Bob", Status: "ACTIVE"},
		},
		[]userRolePermissionRoleRow{
			{UserID: "user-1", RoleID: "role-qc", RoleKey: "QC", RoleName: "QC"},
		},
		[]userRolePermissionAssignmentRow{
			{
				UserID: "user-1", RoleAssignmentID: "assignment-1", RoleType: "SPACE_ADMIN",
				ResourceID: sql.NullString{String: "space-1", Valid: true}, UserGroupID: "group-1",
			},
		},
	)
	if payload.ChangeID != "change-1" || payload.SpaceID != "space-1" || len(payload.Users) != 2 {
		t.Fatalf("payload = %#v", payload)
	}
	if len(payload.Users[0].Assignments) != 1 || payload.Users[0].Assignments[0].RoleType != "SPACE_ADMIN" {
		t.Fatalf("user-1 assignments = %#v", payload.Users[0].Assignments)
	}
	if len(payload.Users[0].Roles) != 1 || payload.Users[0].Roles[0].RoleKey != "QC" {
		t.Fatalf("user-1 roles = %#v", payload.Users[0].Roles)
	}
	if payload.Users[1].Roles == nil || len(payload.Users[1].Roles) != 0 {
		t.Fatalf("user without staff roles must contain an empty roles array: %#v", payload.Users[1].Roles)
	}
	if payload.Users[1].Assignments == nil || len(payload.Users[1].Assignments) != 0 {
		t.Fatalf("revoked user assignments must be an empty array: %#v", payload.Users[1].Assignments)
	}
}
