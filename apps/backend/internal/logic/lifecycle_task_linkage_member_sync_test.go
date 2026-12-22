package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestTaskSyncKeepsExistingMembers(t *testing.T) {
	cases := []struct {
		name         string
		role         string
		nodeInvolved bool
		ruleManaged  bool
		keep         bool
	}{
		{name: "quick opt pd has no node", role: "PD", keep: true},
		{name: "regular sec has no node", role: "SEC", keep: true},
		{name: "dev follows tasks", role: "DEV", nodeInvolved: true, keep: false},
		{name: "qc follows tasks", role: "qc", nodeInvolved: true, keep: false},
		{name: "rule role follows tasks", role: "SEC", ruleManaged: true, keep: false},
		{name: "pmo stays unmanaged", role: "PMO", nodeInvolved: true, keep: true},
		{name: "rule managed pmo follows tasks", role: "PM", ruleManaged: true, keep: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := taskSyncKeepsExistingMembers(tc.role, tc.nodeInvolved, tc.ruleManaged); got != tc.keep {
				t.Fatalf("keep=%v, want %v", got, tc.keep)
			}
		})
	}
}

func TestMembersSyncedFromTasksPreservesRolesWithoutNodes(t *testing.T) {
	got := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PD", Users: []string{"pd-1"}},
		{RoleKey: "UI", Users: []string{"ui-1"}},
		{RoleKey: "SEC", Users: []string{"sec-1"}},
		{RoleKey: "DEV", Users: []string{"dev-old", "dev-stay"}},
		{RoleKey: "QC", Users: []string{"qc-1"}},
		{RoleKey: "PMO", Users: []string{"pmo-1"}},
	}, map[string]map[string]bool{
		"DEV": {"dev-stay": true, "dev-new": true},
		"QC":  {},
	}, map[string]bool{"DEV": true, "QC": true}, nil)

	users := memberUsersByRole(got)
	assertMemberUsers(t, users, "PD", []string{"pd-1"})
	assertMemberUsers(t, users, "UI", []string{"ui-1"})
	assertMemberUsers(t, users, "SEC", []string{"sec-1"})
	assertMemberUsers(t, users, "PMO", []string{"pmo-1"})
	assertMemberUsers(t, users, "DEV", []string{"dev-stay", "dev-new"})
	assertMemberUsers(t, users, "QC", nil)
}

func TestTaskLinkedRoleKeysIgnoresNodesThatSkipTaskGeneration(t *testing.T) {
	linked := taskLinkedRoleKeys([]taskLinkedNode{
		{RoleKey: "PD", SkipTaskGeneration: true},
		{RoleKey: " pd ", SkipTaskGeneration: true},
		{RoleKey: "DEV", SkipTaskGeneration: false},
		{RoleKey: "QC", SkipTaskGeneration: true},
		{RoleKey: "qc", SkipTaskGeneration: false},
		{RoleKey: "  ", SkipTaskGeneration: false},
	})

	if linked["PD"] {
		t.Fatal("skip_task_generation 的节点不应让角色跟任务回写")
	}
	if !linked["DEV"] || !linked["QC"] {
		t.Fatalf("会生成任务的节点应参与回写: %#v", linked)
	}
	if len(linked) != 2 {
		t.Fatalf("linked=%#v", linked)
	}
}

func TestMembersSyncedFromTasksDoesNotEmptyPD(t *testing.T) {
	nodeInvolved := map[string]bool{"PD": true, "QC": true}
	ruleManaged := map[string]bool{"PD": true}

	single := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PD", Users: []string{"pd-1"}},
		{RoleKey: "QC", Users: []string{"qc-1"}},
	}, map[string]map[string]bool{}, nodeInvolved, ruleManaged)
	singleUsers := memberUsersByRole(single)
	assertMemberUsers(t, singleUsers, "PD", []string{"pd-1"})
	assertMemberUsers(t, singleUsers, "QC", nil)

	several := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "pd", Users: []string{"pd-1", "pd-2"}},
	}, map[string]map[string]bool{"PD": {}}, nodeInvolved, nil)
	assertMemberUsers(t, memberUsersByRole(several), "PD", []string{"pd-1", "pd-2"})

	partial := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PD", Users: []string{"pd-1", "pd-2"}},
	}, map[string]map[string]bool{"PD": {"pd-2": true}}, nodeInvolved, ruleManaged)
	assertMemberUsers(t, memberUsersByRole(partial), "PD", []string{"pd-2"})

	alreadyEmpty := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PD", Users: nil},
	}, map[string]map[string]bool{}, nodeInvolved, ruleManaged)
	assertMemberUsers(t, memberUsersByRole(alreadyEmpty), "PD", nil)
}

func TestMembersSyncedFromTasksSkipsWatchers(t *testing.T) {
	got := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "SEC", MemberType: "PARTICIPANT", Users: []string{"sec-1"}},
		{RoleKey: "SEC", MemberType: "WATCHER", Users: []string{"watcher-1"}},
		{RoleKey: "UI", MemberType: "WATCHER", Users: []string{"ui-watcher"}},
	}, nil, nil, nil)

	users := memberUsersByRole(got)
	assertMemberUsers(t, users, "SEC", []string{"sec-1"})
	if _, ok := users["UI"]; ok {
		t.Fatalf("watcher-only role should stay out of task sync: %#v", users)
	}
}

func TestMembersSyncedFromTasksRuleRoleFollowsAssignees(t *testing.T) {
	got := membersSyncedFromTasks([]types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "GA", Users: []string{"ga-1"}},
		{RoleKey: "SEC", Users: []string{"sec-old"}},
	}, map[string]map[string]bool{
		"SEC": {"sec-new": true},
	}, nil, map[string]bool{"SEC": true})

	users := memberUsersByRole(got)
	assertMemberUsers(t, users, "GA", []string{"ga-1"})
	assertMemberUsers(t, users, "SEC", []string{"sec-new"})
}

func memberUsersByRole(members []types.CreateLifecycleProjectMemberRoleGroup) map[string][]string {
	out := make(map[string][]string, len(members))
	for _, member := range members {
		out[member.RoleKey] = member.Users
	}
	return out
}

func assertMemberUsers(t *testing.T, got map[string][]string, role string, want []string) {
	t.Helper()
	users, ok := got[role]
	if !ok {
		t.Fatalf("missing role %s in %#v", role, got)
	}
	if len(users) != len(want) {
		t.Fatalf("role %s users=%v, want %v", role, users, want)
	}
	seen := make(map[string]int, len(users))
	for _, userID := range users {
		seen[userID]++
	}
	for _, userID := range want {
		seen[userID]--
		if seen[userID] < 0 {
			t.Fatalf("role %s users=%v, want %v", role, users, want)
		}
	}
}
