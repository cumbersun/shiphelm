package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestSortLifecycleProjectRoleGroups(t *testing.T) {
	t.Parallel()

	groups := []types.LifecycleProjectRoleGroup{
		{RoleKey: "QC", Users: []types.LifecycleProjectRoleUser{{UserID: "u-qc"}}},
		{RoleKey: "PM", Users: []types.LifecycleProjectRoleUser{{UserID: "u-pm"}}},
		{RoleKey: "PD", Users: []types.LifecycleProjectRoleUser{{UserID: "u-pd"}}},
	}
	roleSortOrders := map[string]int64{
		"PM": 10,
		"PD": 20,
		"QC": 30,
	}

	sortLifecycleProjectRoleGroups(groups, roleSortOrders)

	if groups[0].RoleKey != "PM" || groups[1].RoleKey != "PD" || groups[2].RoleKey != "QC" {
		t.Fatalf("role group order = [%s, %s, %s], want [PM, PD, QC]", groups[0].RoleKey, groups[1].RoleKey, groups[2].RoleKey)
	}
}

func TestSortLifecycleProjectRoleGroupsTieBreakByRoleKey(t *testing.T) {
	t.Parallel()

	groups := []types.LifecycleProjectRoleGroup{
		{RoleKey: "FE", Users: []types.LifecycleProjectRoleUser{{UserID: "u-fe"}}},
		{RoleKey: "BE", Users: []types.LifecycleProjectRoleUser{{UserID: "u-be"}}},
	}
	roleSortOrders := map[string]int64{
		"BE": 50,
		"FE": 50,
	}

	sortLifecycleProjectRoleGroups(groups, roleSortOrders)

	if groups[0].RoleKey != "BE" || groups[1].RoleKey != "FE" {
		t.Fatalf("role group order = [%s, %s], want [BE, FE]", groups[0].RoleKey, groups[1].RoleKey)
	}
}

func TestSortLifecycleProjectRoleUsers(t *testing.T) {
	t.Parallel()

	users := []types.LifecycleProjectRoleUser{
		{UserID: "u-3", JoinedAt: 300, IsPrimary: false},
		{UserID: "u-1", JoinedAt: 100, IsPrimary: true},
		{UserID: "u-2", JoinedAt: 200, IsPrimary: false},
	}

	sorted := sortLifecycleProjectRoleUsers(users)

	if sorted[0].UserID != "u-1" {
		t.Fatalf("first user = %s, want u-1 (primary)", sorted[0].UserID)
	}
	if sorted[1].UserID != "u-2" || sorted[2].UserID != "u-3" {
		t.Fatalf("non-primary order = [%s, %s], want [u-2, u-3]", sorted[1].UserID, sorted[2].UserID)
	}
}

func TestSortLifecycleProjectRoleUsersTieBreakByUserID(t *testing.T) {
	t.Parallel()

	users := []types.LifecycleProjectRoleUser{
		{UserID: "u-b", JoinedAt: 100},
		{UserID: "u-a", JoinedAt: 100},
	}

	sorted := sortLifecycleProjectRoleUsers(users)

	if sorted[0].UserID != "u-a" || sorted[1].UserID != "u-b" {
		t.Fatalf("user order = [%s, %s], want [u-a, u-b]", sorted[0].UserID, sorted[1].UserID)
	}
}
