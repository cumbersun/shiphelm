package repo

import (
	"context"
	"testing"
)

func TestSystemAdminBootstrapperAndBootstrapLocalAdminIdempotency(t *testing.T) {
	db := openLocalAuthTestDB(t)
	credRepo := NewUserLocalCredentialRepository(db)
	bootstrapper := NewSystemAdminBootstrapper(db)
	ctx := context.Background()

	// 1. Bootstrap local admin from empty database.
	bound1, granted1, err := BootstrapLocalAdmin(ctx, credRepo, bootstrapper, "root-admin", "ShipHelm-Root-2026!")
	if err != nil {
		t.Fatalf("first BootstrapLocalAdmin: %v", err)
	}
	if !bound1.Created || !granted1 {
		t.Fatalf("expected created=true granted=true, got created=%v granted=%v", bound1.Created, granted1)
	}

	// Verify system admin query path matches RoleAssignmentsModel.IsSystemAdmin.
	isAdmin := func(uid string) bool {
		var cnt int64
		if err := db.Table("role_assignments ra").
			Joins("JOIN user_group_members ugm ON ugm.user_group_id = ra.user_group_id").
			Where("ugm.user_id = ? AND ra.role_type = 'SYSTEM_ADMIN' AND ra.deleted_at IS NULL AND ugm.deleted_at IS NULL", uid).
			Count(&cnt).Error; err != nil {
			t.Fatalf("count system admin: %v", err)
		}
		return cnt > 0
	}
	if !isAdmin(bound1.UserID) {
		t.Fatal("expected bootstrapped local admin to have SYSTEM_ADMIN role")
	}

	// 2. Second bootstrap run must be completely idempotent (no duplicate groups, assignments, or memberships).
	bound2, granted2, err := BootstrapLocalAdmin(ctx, credRepo, bootstrapper, "root-admin", "ShipHelm-Root-2026!")
	if err != nil {
		t.Fatalf("second BootstrapLocalAdmin: %v", err)
	}
	if bound2.Created || granted2 || bound2.UserID != bound1.UserID {
		t.Fatalf("expected idempotent second run, got bound=%+v granted=%v", bound2, granted2)
	}

	var groupCnt, raCnt, memberCnt int64
	db.Table("user_groups").Where("group_type = 'SYSTEM_ADMIN' AND deleted_at IS NULL").Count(&groupCnt)
	db.Table("role_assignments").Where("role_type = 'SYSTEM_ADMIN' AND deleted_at IS NULL").Count(&raCnt)
	db.Table("user_group_members").Where("user_id = ? AND deleted_at IS NULL", bound1.UserID).Count(&memberCnt)
	if groupCnt != 1 || raCnt != 1 || memberCnt != 1 {
		t.Fatalf("expected 1 group, 1 assignment, 1 membership; got group=%d ra=%d member=%d", groupCnt, raCnt, memberCnt)
	}

	// 3. Another regular user must NOT automatically become system admin.
	regular, err := credRepo.UpsertLocalCredential(ctx, UpsertLocalCredentialInput{
		Username: "regular-user",
		Password: "ShipHelm-User-2026!",
	})
	if err != nil {
		t.Fatalf("create regular user: %v", err)
	}
	if isAdmin(regular.UserID) {
		t.Fatal("regular user must not automatically gain SYSTEM_ADMIN role")
	}
}
