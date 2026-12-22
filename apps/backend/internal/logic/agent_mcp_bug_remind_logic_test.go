package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestBuildAgentBugRemindCandidatesFiltersAndSorts(t *testing.T) {
	items := []types.AgentBugListItem{
		{ID: "critical-new", BugNo: "BUG-4", Title: "critical new", Severity: types.BugSeverityCritical, Status: types.BugStatusNew, CreatedAt: "2026-07-04T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "dev-1", UserName: "Dev"}}},
		{ID: "resolved", BugNo: "BUG-5", Title: "resolved", Severity: types.BugSeverityBlocker, Status: types.BugStatusResolved, CreatedAt: "2026-07-01T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "dev-1", UserName: "Dev"}}},
		{ID: "blocker", BugNo: "BUG-1", Title: "blocker", Severity: types.BugSeverityBlocker, Status: types.BugStatusHandling, CreatedAt: "2026-07-03T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "dev-2", UserName: "Dev 2"}}},
		{ID: "critical-old", BugNo: "BUG-2", Title: "critical old", Severity: types.BugSeverityCritical, Status: types.BugStatusReopened, CreatedAt: "2026-07-02T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "dev-1", UserName: "Dev"}}},
		{ID: "closed", BugNo: "BUG-6", Title: "closed", Severity: types.BugSeverityBlocker, Status: types.BugStatusClosed, CreatedAt: "2026-07-01T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "dev-1", UserName: "Dev"}}},
		{ID: "missing-assignee", BugNo: "BUG-7", Title: "missing", Severity: types.BugSeverityBlocker, Status: types.BugStatusNew, CreatedAt: "2026-07-01T08:00:00+08:00"},
		{ID: "self-only", BugNo: "BUG-8", Title: "self", Severity: types.BugSeverityBlocker, Status: types.BugStatusNew, CreatedAt: "2026-07-01T08:00:00+08:00", Assignees: []types.AssigneeInfo{{UserId: "viewer-1", UserName: "Me"}}},
	}

	got := buildAgentBugRemindCandidates(items, "viewer-1")

	wantIDs := []string{"blocker", "critical-old", "critical-new"}
	if len(got) != len(wantIDs) {
		t.Fatalf("candidate count=%d, want %d: %+v", len(got), len(wantIDs), got)
	}
	for index, wantID := range wantIDs {
		if got[index].BugID != wantID {
			t.Fatalf("candidate[%d].BugID=%q, want %q", index, got[index].BugID, wantID)
		}
	}
}

func TestDecodeAgentBugRemindArgumentsStrictAndNormalized(t *testing.T) {
	arguments, err := decodeAgentBugRemindArguments(json.RawMessage(`{"bug_id":" bug-1 ","note":" 请尽快处理 "}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if arguments.BugID != "bug-1" || arguments.Note != "请尽快处理" {
		t.Fatalf("arguments=%+v", arguments)
	}

	for _, raw := range []string{
		`{"note":"x"}`,
		`{"bug_id":"   "}`,
		`{"bug_id":"bug-1","recipient_user_ids":["user-1"]}`,
	} {
		if _, err := decodeAgentBugRemindArguments(json.RawMessage(raw)); err == nil {
			t.Fatalf("expected validation error for %s", raw)
		}
	}
}

func TestNormalizeAgentBugRemindCandidateRequestRequiresRequirement(t *testing.T) {
	request, err := normalizeAgentBugRemindCandidateRequest(&types.AgentBugRemindCandidateRequest{RequirementID: " req-1 "})
	if err != nil || request.RequirementID != "req-1" {
		t.Fatalf("request=%+v err=%v", request, err)
	}
	if _, err := normalizeAgentBugRemindCandidateRequest(&types.AgentBugRemindCandidateRequest{}); err == nil {
		t.Fatal("expected missing requirement validation")
	}
}

func TestRemindAgentBugWithPlatformLogicDelegatesOrdinaryBehavior(t *testing.T) {
	called := false
	logic := &AgentMCPLogic{bugRemindOverride: func(id string, request *types.RemindBugReq) (*types.RemindBugData, error) {
		called = true
		if id != "bug-1" || request.Note != "请尽快处理" {
			t.Fatalf("id=%q request=%+v", id, request)
		}
		return &types.RemindBugData{Sent: true, TargetUserId: "dev-1", TargetUserName: "Dev"}, nil
	}}

	result, err := logic.remindAgentBugWithPlatformLogic("bug-1", &types.RemindBugReq{Note: "请尽快处理"})

	if err != nil || !called || !result.Sent || result.TargetUserId != "dev-1" {
		t.Fatalf("result=%+v called=%v err=%v", result, called, err)
	}
}
