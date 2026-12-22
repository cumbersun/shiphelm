package auto

import (
	"database/sql"
	"reflect"
	"testing"
)

func TestAssembleBusinessPermissionContainsOnlyOneBusiness(t *testing.T) {
	data := businessPermissionData{
		spaceID:  "space-1",
		business: businessPermissionBusinessRow{ID: "business-1", Name: "支付", Status: "ACTIVE"},
		groups: []businessPermissionGroupRow{
			{ID: "group-business", SpaceID: validString("space-1"), Name: "支付研发", GroupType: "NORMAL"},
			{ID: "group-space-admin", SpaceID: validString("space-1"), Name: "空间管理员", GroupType: "SPACE_ADMIN"},
			{ID: "group-system-admin", Name: "系统管理员", GroupType: "SYSTEM_ADMIN"},
		},
		members: []businessPermissionMemberRow{
			{UserGroupID: "group-business", UserID: "user-business", UserKey: "Alice-BE", Username: "Alice", Status: "ACTIVE"},
			{UserGroupID: "group-space-admin", UserID: "user-space-admin", UserKey: "Bob", Username: "Bob", Status: "ACTIVE"},
			{UserGroupID: "group-system-admin", UserID: "user-system-admin", UserKey: "Carol", Username: "Carol", Status: "ACTIVE"},
		},
		userRoles: []businessPermissionUserRoleRow{
			{UserID: "user-business", RoleID: "role-be", RoleKey: "BE", RoleName: "后端"},
		},
		roles: []businessPermissionRoleRow{
			{UserGroupID: "group-space-admin", RoleType: "SPACE_ADMIN", ResourceID: validString("space-1")},
			{UserGroupID: "group-system-admin", RoleType: "SYSTEM_ADMIN"},
		},
		bindings: []businessPermissionBindingRow{
			{UserGroupID: "group-business", BusinessID: "business-1", PermissionGroupID: validString("permission-group-1")},
		},
		permissions: []businessPermissionCatalogRow{
			{PermissionGroupID: "permission-group-1", GroupKey: "business-member", GroupName: "业务线成员", GroupType: "BUSINESS", PermissionItemID: validString("item-1"), ItemKey: validString("business.view"), ItemName: validString("查看业务线")},
		},
	}

	payload := assembleBusinessPermission(data)
	if payload.Business.BusinessID != "business-1" || payload.SpaceID != "space-1" {
		t.Fatalf("payload scope = %s/%s", payload.SpaceID, payload.Business.BusinessID)
	}
	if len(payload.Users) != 3 || len(payload.Business.Members) != 3 {
		t.Fatalf("users/members = %d/%d, want 3/3", len(payload.Users), len(payload.Business.Members))
	}
	gotIDs := []string{payload.Business.Members[0].UserID, payload.Business.Members[1].UserID, payload.Business.Members[2].UserID}
	if !reflect.DeepEqual(gotIDs, []string{"user-business", "user-space-admin", "user-system-admin"}) {
		t.Fatalf("member ids = %#v", gotIDs)
	}
	if got := payload.Business.Members[0].PermissionKeys; !reflect.DeepEqual(got, []string{"business.view"}) {
		t.Fatalf("business permission keys = %#v", got)
	}
	if got := payload.Business.Members[0].Roles; len(got) != 1 || got[0].RoleKey != "BE" {
		t.Fatalf("business member roles = %#v", got)
	}
}

func TestAssembleBusinessPermissionDeletedBusinessRevokesAccess(t *testing.T) {
	payload := assembleBusinessPermission(businessPermissionData{
		spaceID: "space-1",
		business: businessPermissionBusinessRow{
			ID: "business-1", DeletedAt: sql.NullTime{Valid: true},
		},
		groups: []businessPermissionGroupRow{{ID: "ignored"}},
	})
	if !payload.Business.Deleted || len(payload.Users) != 0 || len(payload.Business.Members) != 0 {
		t.Fatalf("deleted payload must revoke all access: %#v", payload)
	}
}

func validString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}
