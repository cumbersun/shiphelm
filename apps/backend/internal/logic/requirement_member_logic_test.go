package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

func TestMergeRequirementMembersWithExistingEmptyRolesPreservesEmptyRoleSlots(t *testing.T) {
	existing := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "QC", MemberType: "PARTICIPANT", Users: []string{}},
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{"dev-1"}},
	}
	synced := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{"dev-1"}},
		{RoleKey: "PMO", MemberType: "WATCHER", Users: []string{"watcher-1"}},
	}

	merged := mergeRequirementMembersWithExistingEmptyRoles(existing, synced)

	if !hasRequirementMemberGroup(merged, "QC", "PARTICIPANT", nil) {
		t.Fatalf("missing empty QC role slot: %#v", merged)
	}
	if !hasRequirementMemberGroup(merged, "DEV", "PARTICIPANT", []string{"dev-1"}) {
		t.Fatalf("missing DEV members: %#v", merged)
	}
	if !hasRequirementMemberGroup(merged, "PMO", "WATCHER", []string{"watcher-1"}) {
		t.Fatalf("missing watcher: %#v", merged)
	}
}

func TestMergeRequirementMembersWithExistingEmptyRolesDoesNotResurrectRemovedPopulatedRoles(t *testing.T) {
	existing := []types.CreateLifecycleProjectMemberRoleGroup{{RoleKey: "QC", MemberType: "PARTICIPANT", Users: []string{"qc-1"}}}
	merged := mergeRequirementMembersWithExistingEmptyRoles(existing, nil)
	if len(merged) != 0 {
		t.Fatalf("merged = %#v", merged)
	}
}

func TestBuildRequirementMembersActivityEventsDoesNotRemoveEmptyRoleWhenAddingWatcher(t *testing.T) {
	before := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "QC", MemberType: "PARTICIPANT", Users: []string{}},
	}
	after := mergeRequirementMembersWithExistingEmptyRoles(before, []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PMO", MemberType: "WATCHER", Users: []string{"watcher-1"}},
	})
	commands := buildRequirementMembersActivityEvents(context.Background(), nil, "req-1", before, after, time.Date(2026, 8, 14, 2, 0, 0, 0, time.UTC))
	if len(commands) != 0 {
		t.Fatalf("commands = %#v", commands)
	}
}

func hasRequirementMemberGroup(groups []types.CreateLifecycleProjectMemberRoleGroup, roleKey, memberType string, users []string) bool {
	wantKey := roleKey + "|" + memberType
	for _, group := range groups {
		if requirementMemberGroupKey(group) != wantKey {
			continue
		}
		if len(users) != len(group.Users) {
			return false
		}
		for i, userID := range users {
			if group.Users[i] != userID {
				return false
			}
		}
		return true
	}
	return false
}
