package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestShouldAutoCompleteRequirementCard(t *testing.T) {
	progress := &types.LifecycleMemberProgress{TotalAssignees: 2, CompletedAssignees: 2}
	if !shouldAutoCompleteRequirementCard(progress, string(types.LifecycleCardStatusActive)) {
		t.Fatal("all assignees completed on active node should auto-complete card")
	}
	if shouldAutoCompleteRequirementCard(&types.LifecycleMemberProgress{TotalAssignees: 2, CompletedAssignees: 1}, string(types.LifecycleCardStatusActive)) {
		t.Fatal("partial completion should not auto-complete card")
	}
	if shouldAutoCompleteRequirementCard(progress, string(types.LifecycleCardStatusDone)) {
		t.Fatal("closed node should not auto-complete again")
	}
}

func TestVisibleRequirementCardsCompleted(t *testing.T) {
	visibleRoles := map[string]struct{}{"role-pd": {}}

	tests := []struct {
		name             string
		extra            lifecycleRequirementExtra
		nodeCodeToRoleID map[string]string
		validRoleSet     map[string]struct{}
		want             bool
	}{
		{
			name: "visible done and skipped cards complete while hidden and missing nodes are ignored",
			extra: lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{
				"P1":    {Status: types.LifecycleCardStatusDone},
				"P2":    {Status: types.LifecycleCardStatusSkipped},
				"V3":    {Status: types.LifecycleCardStatusActive},
				"ghost": {Status: types.LifecycleCardStatusActive},
			}},
			nodeCodeToRoleID: map[string]string{
				"P1": "role-pd",
				"P2": "",
				"V3": "role-dev",
			},
			validRoleSet: visibleRoles,
			want:         true,
		},
		{
			name: "active visible card blocks completion",
			extra: lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{
				"P1": {Status: types.LifecycleCardStatusActive},
			}},
			nodeCodeToRoleID: map[string]string{"P1": "role-pd"},
			validRoleSet:     visibleRoles,
			want:             false,
		},
		{
			name: "empty member role set treats actual nodes as visible",
			extra: lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{
				"V3": {Status: types.LifecycleCardStatusDone},
			}},
			nodeCodeToRoleID: map[string]string{"V3": "role-dev"},
			validRoleSet:     map[string]struct{}{},
			want:             true,
		},
		{
			name: "no visible actual nodes does not complete requirement",
			extra: lifecycleRequirementExtra{Cards: map[string]types.LifecycleCardState{
				"ghost": {Status: types.LifecycleCardStatusDone},
			}},
			nodeCodeToRoleID: map[string]string{},
			validRoleSet:     visibleRoles,
			want:             false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := visibleRequirementCardsCompleted(tt.extra, tt.nodeCodeToRoleID, tt.validRoleSet); got != tt.want {
				t.Fatalf("visibleRequirementCardsCompleted() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNodeStatusAllowsDownstreamWork(t *testing.T) {
	for _, status := range []string{string(types.LifecycleCardStatusDone), string(types.LifecycleCardStatusSkipped), "completed"} {
		if !nodeStatusAllowsDownstreamWork(status) {
			t.Fatalf("status %q should allow downstream work", status)
		}
	}
	for _, status := range []string{"active", "pending", ""} {
		if nodeStatusAllowsDownstreamWork(status) {
			t.Fatalf("status %q should block downstream work", status)
		}
	}
}

func TestTaskCompletionShouldSyncLifecycle(t *testing.T) {
	for _, status := range []string{"completed", "success", "done"} {
		if !taskCompletionShouldSyncLifecycle(status) {
			t.Fatalf("status %q should sync lifecycle", status)
		}
	}
	for _, status := range []string{"running", "failed", "cancelled", ""} {
		if taskCompletionShouldSyncLifecycle(status) {
			t.Fatalf("status %q should not sync lifecycle", status)
		}
	}
}

func TestNodeStatusFromWorkItemCounts(t *testing.T) {
	for _, tc := range []struct {
		name       string
		total      int64
		incomplete int64
		running    int64
		want       string
	}{
		{name: "all pending", total: 2, incomplete: 2, want: "pending"},
		{name: "one running", total: 2, incomplete: 2, running: 1, want: "active"},
		{name: "one completed and one pending", total: 2, incomplete: 1, want: "active"},
		{name: "all completed", total: 2, want: "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nodeStatusFromWorkItemCounts(tc.total, tc.incomplete, tc.running); got != tc.want {
				t.Fatalf("node status = %q, want %q", got, tc.want)
			}
		})
	}
}
