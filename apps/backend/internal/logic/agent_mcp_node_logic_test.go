package logic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAssignNodesAtomicBatchNormalizesEveryAssignmentBeforeMutation(t *testing.T) {
	raw := json.RawMessage(`{
		"requirement_id":"req-1",
		"assignments":[
			{"node_id":"node-2","member_user_ids":["user-3","user-3","user-2"]},
			{"node_id":"node-1","member_user_ids":[]}
		]
	}`)

	arguments, err := decodeAgentNodeAssignArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.RequirementID != "req-1" || len(arguments.Assignments) != 2 {
		t.Fatalf("arguments=%+v", arguments)
	}
	if arguments.Assignments[0].NodeID != "node-1" || arguments.Assignments[1].NodeID != "node-2" {
		t.Fatalf("assignments must have stable node order: %+v", arguments.Assignments)
	}
	if got := arguments.Assignments[1].MemberUserIDs; !reflect.DeepEqual(got, []string{"user-2", "user-3"}) {
		t.Fatalf("member ids must be deduplicated in stable order: %v", got)
	}
}

func TestCompleteNodeDecodesOnlyCompleteTransition(t *testing.T) {
	arguments, err := decodeAgentNodeTransitionArguments(json.RawMessage(`{
		"requirement_id":" req-1 ",
		"node_id":" node-1 ",
		"transition":"complete",
		"completion_note":" shipped "
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if arguments.RequirementID != "req-1" || arguments.NodeID != "node-1" || arguments.CompletionNote != "shipped" {
		t.Fatalf("arguments=%+v", arguments)
	}
	for _, raw := range []json.RawMessage{
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","transition":"skip"}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","transition":"complete","force":true}`),
		json.RawMessage(`{"requirementId":"req-1","node_id":"node-1","transition":"complete"}`),
		json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","transition":"complete","completion_note":"` + strings.Repeat("x", 2001) + `"}`),
	} {
		if _, err := decodeAgentNodeTransitionArguments(raw); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("raw=%s err=%v", raw, err)
		}
	}
}

func TestCompleteNodeBusinessRuleErrorKeepsStructuredDetails(t *testing.T) {
	blocked := &AgentBusinessRuleBlockedError{Blockers: []types.AgentBlocker{{
		Type: "work_item", ID: "work-1", Title: "Fix blocker", Reason: "not completed", SuggestedAction: "complete the work item",
	}}}
	if !errors.Is(blocked, ErrAgentBusinessRule) {
		t.Fatalf("error must unwrap business sentinel: %v", blocked)
	}
	response := failedAgentActionResponse("act-1", blocked)
	details, ok := response.Error.Details.(map[string]any)
	if !ok {
		t.Fatalf("details=%#v", response.Error.Details)
	}
	blockers, ok := details["blockers"].([]types.AgentBlocker)
	if !ok || len(blockers) != 1 || blockers[0].ID != "work-1" {
		t.Fatalf("details=%#v", details)
	}
}

func TestAgentNodeIncompleteWorkItemBlockersMatchLifecycleRule(t *testing.T) {
	blockers := agentNodeIncompleteWorkItemBlockers([]agentNodeCompletionWorkItem{
		{ID: "work-2", Title: "Pending task", Status: "pending"},
		{ID: "work-1", Title: "Completed task", Status: "completed"},
		{ID: "work-3", Title: "Active task", Status: "in_progress"},
		{ID: "work-4", Title: "Malformed completed task", Status: "completed "},
	})
	if len(blockers) != 3 {
		t.Fatalf("blockers=%+v", blockers)
	}
	if blockers[0].ID != "work-2" || blockers[1].ID != "work-3" || blockers[2].ID != "work-4" {
		t.Fatalf("blockers must be stable and exclude completed work items: %+v", blockers)
	}
	for _, blocker := range blockers {
		if blocker.Type != "work_item" || blocker.SuggestedAction != "complete the work item" {
			t.Fatalf("unexpected blocker=%+v", blocker)
		}
	}
}

func TestCompleteNodeTreatsTerminalSpellingsAsClosed(t *testing.T) {
	for _, status := range []string{"skipped", "terminated", " TERMINATED "} {
		if !agentNodeCompletionClosed(status) {
			t.Fatalf("status %q must be closed", status)
		}
	}
	for _, status := range []string{"active", "done", "completed"} {
		if agentNodeCompletionClosed(status) {
			t.Fatalf("status %q must remain idempotently completable", status)
		}
	}
}

func TestSelectRequirementCardNodePrefersStableIDAcrossDuplicateCodes(t *testing.T) {
	phaseOne := &model.RequirementPhases{Id: "phase-1"}
	phaseTwo := &model.RequirementPhases{Id: "phase-2"}
	first := &model.RequirementNodes{Id: "node-1", RequirementPhaseId: phaseOne.Id, NodeCode: "P1"}
	target := &model.RequirementNodes{Id: "node-2", RequirementPhaseId: phaseTwo.Id, NodeCode: "P1"}

	node, phase := selectRequirementCardNode([]requirementPhaseNodes{
		{phase: phaseOne, nodes: []*model.RequirementNodes{first}},
		{phase: phaseTwo, nodes: []*model.RequirementNodes{target}},
	}, target.Id)

	if node != target || phase != phaseTwo {
		t.Fatalf("stable id resolved wrong duplicate: node=%+v phase=%+v", node, phase)
	}
}

func TestCanonicalArtifactCompletionRuleIsShared(t *testing.T) {
	if reason := nodeArtifactCompletionBlockReason([]string{"DRAFT"}); reason != "draft_without_final" {
		t.Fatalf("draft reason=%q", reason)
	}
	if reason := nodeArtifactCompletionBlockReason([]string{"DRAFT", "FINAL"}); reason != "" {
		t.Fatalf("draft plus final reason=%q", reason)
	}
}

func TestCompleteNodePermissionUsesLockedMembershipSnapshot(t *testing.T) {
	logic, _, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	logic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	logic.ctx = context.WithValue(logic.ctx, ctxkey.PermissionDataKey, map[string]interface{}{})
	logic.lifecycle.ctx = logic.ctx
	node := &model.RequirementNodes{Id: "node-1"}
	if err := logic.ensureAgentNodeCompletionPermissionFromSnapshot(node, &agentNodeCompletionSnapshot{}); !errors.Is(err, ErrPermCardComplete) {
		t.Fatalf("unauthorized err=%v", err)
	}
	if err := logic.ensureAgentNodeCompletionPermissionFromSnapshot(node, &agentNodeCompletionSnapshot{
		Members: []agentNodeCompletionMember{{UserID: "actor-1"}},
	}); err != nil {
		t.Fatalf("member err=%v", err)
	}
}

func TestCompleteNodeRejectsFrozenRequirementBeforeNodeMutation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 14, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLockStatus(mock, now, "TERMINATED")
	_, err := logic.prepareAgentNodeCompletionExecution(types.AgentNodeTransitionArguments{
		RequirementID: "req-1", NodeID: "node-1", Transition: "complete",
	})
	if !errors.Is(err, ErrRequirementTerminated) {
		t.Fatalf("err=%v, want ErrRequirementTerminated", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentNodeRequirementFrozenMatchesLifecycleStatusMapping(t *testing.T) {
	tests := []struct {
		name   string
		status string
		frozen bool
	}{
		{name: "active", status: "ACTIVE", frozen: false},
		{name: "legacy completed", status: "COMPLETED", frozen: false},
		{name: "done", status: "DONE", frozen: true},
		{name: "terminated", status: "TERMINATED", frozen: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requirement := &model.Requirements{Status: test.status}
			if got := agentNodeRequirementFrozen(requirement); got != test.frozen {
				t.Fatalf("status=%q frozen=%v want=%v", test.status, got, test.frozen)
			}
		})
	}
	if !agentNodeRequirementFrozen(nil) {
		t.Fatal("nil requirement must remain frozen")
	}
}

func TestCompleteNodeRejectsCrossRequirementNodeBeforeDependencyReads(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 14, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLock(mock, now)
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*order by id asc.*for update`).
		WithArgs("node-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "node_code", "status", "updated_at"}).
			AddRow("node-1", "req-other", "P1", "active", now))
	_, err := logic.prepareAgentNodeCompletionExecution(types.AgentNodeTransitionArguments{
		RequirementID: "req-1", NodeID: "node-1", Transition: "complete",
	})
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteNodeValidatesUnderStableDependencyLocks(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 14, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLockStatus(mock, now, "COMPLETED")
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*order by id asc.*for update`).
		WithArgs("node-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "node_code", "title", "status", "updated_at", "input_context", "output_summary", "extra"}).
			AddRow("node-1", "req-1", "P1", "Plan", "active", now, `{}`, `{}`, `{}`))
	mock.ExpectQuery(`(?is)select id, title, status, assignee_user_id from "work_items".*order by id asc.*for share`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "status", "assignee_user_id"}).
		AddRow("work-1", "Completed task", "completed", nil))
	mock.ExpectQuery(`(?is)select "?user_id"? from "requirement_node_members".*order by id asc.*for share`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"user_id"}))

	_, err := logic.prepareAgentNodeCompletionExecution(types.AgentNodeTransitionArguments{
		RequirementID: "req-1", NodeID: "node-1", Transition: "complete",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalNodeCompletionRejectsIncompleteWorkItems(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 14, 30, 0, 0, time.UTC)
	requirementExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"active","runCompleted":false}}}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*for update`).
		WithArgs("node-1", 1).WillReturnRows(agentTestNodeRows(now, "node-1", "phase-1", "P1", "active"))
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."work_items" wi where wi\.requirement_node_id = \$1.*wi\.status <> 'completed'`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	_, err := logic.lifecycle.completeRequirementNodeStateInTx(
		"req-1",
		"node-1",
		&types.LifecycleCompleteCardRequest{Remark: "done"},
	)
	if err == nil || !strings.Contains(err.Error(), "还有 1 个工作项未完成") {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalNodeCompletionRejectsFrozenRequirementBeforeWorkItemCheck(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 14, 30, 0, 0, time.UTC)
	requirementExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"active","runCompleted":false}}}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "TERMINATED", requirementExtra))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*for update`).
		WithArgs("node-1", 1).WillReturnRows(agentTestNodeRows(now, "node-1", "phase-1", "P1", "active"))

	_, err := logic.lifecycle.completeRequirementNodeStateInTx(
		"req-1",
		"node-1",
		&types.LifecycleCompleteCardRequest{Remark: "done"},
	)
	if !errors.Is(err, ErrRequirementTerminated) {
		t.Fatalf("err=%v, want ErrRequirementTerminated", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalNodeCompletionAlreadyDoneIsIdempotent(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	completedAt := time.Date(2026, 8, 13, 9, 30, 0, 0, time.UTC)
	requirementExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"done","runCompleted":true}}}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(completedAt, "ACTIVE", requirementExtra))
	nodeRows := agentTestNodeRows(completedAt, "node-1", "phase-1", "P1", "done")
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*for update`).
		WithArgs("node-1", 1).WillReturnRows(nodeRows)

	state, err := logic.lifecycle.completeRequirementNodeStateInTx("req-1", "node-1", &types.LifecycleCompleteCardRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if !state.alreadyCompleted || !state.completedAt.Equal(completedAt) || state.actorID != "" {
		t.Fatalf("state=%+v", state)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteNodeAuditFailureRollsBackBusinessMutation(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000091"
	auditErr := errors.New("audit insert failed")
	meta := AgentAuditMeta{ActionID: actionID, Tool: "codrive.node.transition", Intent: "node.complete", ResourceType: "NODE", ResourceID: "node-1", ActionType: "AGENT_NODE_COMPLETE"}
	mock.ExpectBegin()
	mock.ExpectExec(`(?i)update "requirement_nodes" set "status"=\$1 where id = \$2`).WithArgs("done", "node-1").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAgentNodeCompletionAuditInsert(mock, "succeeded", actionID, nil, auditErr)
	mock.ExpectRollback()
	expectAgentNodeCompletionAuditInsert(mock, "failed", actionID, sqlmock.NewResult(1, 1), nil)
	notificationRan := make(chan struct{}, 1)
	logic.lifecycle.lifecyclePushSenderOverride = func(*LifecycleAPILogic, larknotify.LifecyclePush) {
		notificationRan <- struct{}{}
	}

	_, err := logic.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if err := tx.svcCtx.DefaultDB.WithContext(tx.ctx).Table("requirement_nodes").Where("id = ?", "node-1").Update("status", "done").Error; err != nil {
			return nil, err
		}
		tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
			run.sendLifecyclePushAsync(larknotify.LifecyclePush{})
		})
		return &types.AgentActionResponse{OK: true, Status: "succeeded", ActionID: actionID, Result: map[string]any{"node_id": "node-1"}, ChangeRecords: []types.AgentChangeRecord{}}, nil
	})
	if !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("err=%v", err)
	}
	select {
	case <-notificationRan:
		t.Fatal("node notification ran despite audit rollback")
	case <-time.After(25 * time.Millisecond):
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCompleteNodeCanonicalRollupAuditAndActionResult(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	logic.ctx = context.WithValue(logic.ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic.lifecycle.ctx = logic.ctx
	notificationRan := make(chan larknotify.LifecyclePush, 1)
	logic.lifecycle.lifecyclePushSenderOverride = func(_ *LifecycleAPILogic, push larknotify.LifecyclePush) {
		notificationRan <- push
	}
	now := time.Date(2026, 7, 14, 15, 0, 0, 0, time.UTC)
	actionID := "act_1784037600000_00000000-0000-4000-8000-000000000099"
	arguments := types.AgentNodeTransitionArguments{RequirementID: "req-1", NodeID: "node-1", Transition: "complete", CompletionNote: "shipped"}
	argumentsJSON, err := json.Marshal(arguments)
	if err != nil {
		t.Fatal(err)
	}

	requirementExtra := `{"lifecycle":{"members":[],"cards":{"P1":{"status":"active","runCompleted":false}}}}`
	// CompleteNode resolves both arguments.RequirementID and the path requirementID
	// before starting the transaction when the caller passes a requirement_no-like ref ("req-1").
	for range 2 {
		mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where requirement_no = \$1 limit 1`).
			WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*for update`).
		WithArgs("node-1").WillReturnRows(agentTestNodeRows(now, "node-1", "phase-2", "P1", "active"))
	mock.ExpectQuery(`(?is)select id, title, status, assignee_user_id from "work_items".*for share`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"id", "title", "status", "assignee_user_id"}).
		AddRow("work-1", "Completed task", "completed", nil))
	mock.ExpectQuery(`(?is)select "?user_id"? from "requirement_node_members".*for share`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"user_id"}))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id = \$1.*for update`).
		WithArgs("node-1", 1).WillReturnRows(agentTestNodeRows(now, "node-1", "phase-2", "P1", "active"))
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."work_items" wi where wi\.requirement_node_id = \$1.*wi\.status <> 'completed'`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectQuery(`(?is)SELECT r\.id,.*AS status_text FROM requirements r`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text"}).AddRow("req-1", "设计中"))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_nodes" where requirement_id = \$1.*order by requirement_phase_id asc, sort_order asc`).
		WithArgs("req-1").WillReturnRows(agentTestNodeRows(now, "node-1", "phase-2", "P1", "active"))
	mock.ExpectExec(`(?is)update "public"\."requirements" set .*updated_at = now\(\) where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?is)update "public"\."requirement_nodes" set assignee_user_id = \$2.*where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?is)update "requirement_nodes" set .*closed_at.*closed_by_user_id.*where id = \$5`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)select extra, current_visible_node_id from requirements where id = \$1`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"extra"}).AddRow(requirementExtra))
	mock.ExpectQuery(`(?is)select rn.id as node_id.*from requirement_nodes rn.*order by rp.phase_order asc`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"node_id", "node_code", "status", "role_key", "phase_order", "sort_order"}).
		AddRow("node-1", "P1", "done", "", 2, 1))
	mock.ExpectQuery(`(?is)select distinct wi.requirement_node_id.*from work_items wi`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"requirement_node_id"}))
	mock.ExpectExec(`(?is)update requirements set current_visible_node_id = \$1.*where id = \$2`).
		WithArgs(nil, "req-1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?is)SELECT COALESCE\(NULLIF\(BTRIM\(tn\.status_text\), ''\), n\.title\) AS status_text FROM requirement_nodes n`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow("设计中"))
	mock.ExpectQuery(`(?is)SELECT r\.id,.*AS status_text,\s*rn_visible\.title AS node_title FROM requirements r`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status_text", "node_title"}))
	mock.ExpectQuery(`(?is)select id, status,.*reviewType.*from work_items.*requirement_node_id = \$1`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "review_type", "blocks_next"}))
	// The full canonical completion path reloads member progress by stable node
	// ID. Two phases intentionally reuse P1; all downstream reads must stay on
	// node-1 rather than the first legacy code match (node-other).
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now, "ACTIVE", requirementExtra))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_phases" where requirement_id = \$1.*order by phase_order asc`).
		WithArgs("req-1").WillReturnRows(agentTestPhaseRows(now,
		agentTestPhaseRow{"phase-1", "DISCOVERY", 1}, agentTestPhaseRow{"phase-2", "DELIVERY", 2}))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_nodes" where requirement_phase_id = \$1.*order by sort_order asc`).
		WithArgs("phase-1").WillReturnRows(agentTestNodeRows(now, "node-other", "phase-1", "P1", "active"))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirement_nodes" where requirement_phase_id = \$1.*order by sort_order asc`).
		WithArgs("phase-2").WillReturnRows(agentTestNodeRows(now, "node-1", "phase-2", "P1", "done"))
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."requirement_assets" where deleted_at is null and requirement_id = \$1`).
		WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	expectAgentNodeEmptyArtifactList(mock, "node-1")
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."requirement_tasks" where deleted_at is null and requirement_id = \$1 and requirement_node_id = \$2`).
		WithArgs("req-1", "node-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(0))
	mock.ExpectExec(`(?is)update "requirement_node_members" set "deleted_at"=\$1,"updated_at"=\$2 where requirement_node_id = \$3 and deleted_at is null`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "node-1").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`(?is)select \* from "requirement_node_members" where requirement_node_id = \$1 and deleted_at is null order by sort_order asc, created_at asc`).
		WithArgs("node-1").WillReturnRows(agentTestNodeMemberRows())
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id = \$1 limit 1`).
		WithArgs("user-1").WillReturnRows(agentTestUserRows(now, "user-1"))
	mock.ExpectQuery(`(?is)select closed_by_user_id, closed_at from "requirement_nodes" where id = \$1`).
		WithArgs("node-1").WillReturnRows(sqlmock.NewRows([]string{"closed_by_user_id", "closed_at"}).AddRow(nil, now))
	expectAgentNodeEmptyArtifactList(mock, "node-1")
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id = \$1 limit 1`).
		WithArgs("user-1").WillReturnRows(agentTestUserRows(now, "user-1"))
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id in \(\$1\).*order by created_at desc`).
		WithArgs("user-1").WillReturnRows(agentTestUserRows(now, "user-1"))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now.Add(time.Second), "COMPLETED", `{"lifecycle":{"members":[],"cards":{"P1":{"status":"done","runCompleted":true}}}}`))
	expectAgentNodeCompletionAuditInsert(mock, "succeeded", actionID, sqlmock.NewResult(1, 1), nil)
	mock.ExpectCommit()
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 limit 1`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithExtra(now.Add(time.Second), "COMPLETED", `{"lifecycle":{"members":[],"cards":{"P1":{"status":"done","runCompleted":true}}}}`))

	response, err := logic.CompleteNode("req-1", "node-1", &types.AgentNodeTransitionRequest{
		Arguments:  argumentsJSON,
		MCPContext: types.AgentMCPContext{ActionID: actionID, SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator", RequestID: "request-99", MCPTool: "codrive.node.transition"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Status != "succeeded" || response.ActionID != actionID {
		t.Fatalf("response=%+v", response)
	}
	result := response.Result.(map[string]any)
	if result["node_id"] != "node-1" || result["requirement_status"] != "COMPLETED" {
		t.Fatalf("result=%#v", result)
	}
	select {
	case push := <-notificationRan:
		if push.RequirementID != "req-1" || !strings.Contains(push.NodeName, "P1") {
			t.Fatalf("canonical after-commit notification=%+v", push)
		}
	case <-time.After(time.Second):
		t.Fatal("canonical node notification was not run after commit")
	}

	auditContext, _ := json.Marshal(map[string]any{
		"executionStatus": "succeeded", "result": response.Result, "resultRef": response.ResultRef, "changeRecords": response.ChangeRecords,
	})
	auditQuery := `select id,resource_type,resource_id,action_type,actor_id,actor_name,actor_ip,prev_state,context,created_at from "public"\."audit_logs" where context ->> 'actionId' = \$1 and actor_id = \$2 order by created_at desc limit 1`
	mock.ExpectQuery(auditQuery).WithArgs(actionID, "user-1").WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
		AddRow(1, "NODE", "node-1", "AGENT_NODE_COMPLETE", "user-1", nil, nil, `{}`, string(auditContext), now))
	stored, err := logic.GetActionResult(actionID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.OK || stored.ActionID != response.ActionID || stored.Status != "succeeded" {
		t.Fatalf("stored=%+v", stored)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectAgentNodeCompletionAuditInsert(mock sqlmock.Sqlmock, status, actionID string, result driver.Result, insertErr error) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	expectation := mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"NODE", "node-1", "AGENT_NODE_COMPLETE", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg(),
	)
	if insertErr != nil {
		expectation.WillReturnError(insertErr)
		return
	}
	expectation.WillReturnResult(result)
	if status != "succeeded" {
		return
	}
	mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", agentRequirementChangeProjectionAction, "user-1", nil, nil, "{}",
		agentRequirementProjectionContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg(),
	).WillReturnResult(sqlmock.NewResult(1, 1))
}

func TestAssignNodesRejectsInvalidSecondAssignmentBeforeMutation(t *testing.T) {
	raw := json.RawMessage(`{
		"requirement_id":"req-1",
		"assignments":[
			{"node_id":"node-1","member_user_ids":["user-1"]},
			{"node_id":"node-2","member_user_ids":[""]}
		]
	}`)

	if _, err := decodeAgentNodeAssignArguments(raw); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestAssignNodesRejectsDuplicateNodeAndUnknownFields(t *testing.T) {
	for _, raw := range []json.RawMessage{
		json.RawMessage(`{"requirement_id":"req-1","assignments":[{"node_id":"node-1","member_user_ids":[]},{"node_id":"node-1","member_user_ids":[]}]}`),
		json.RawMessage(`{"requirement_id":"req-1","assignments":[{"node_id":"node-1","member_user_ids":[],"memberUserIds":[]}]}`),
		json.RawMessage(`{"requirementId":"req-1","assignments":[{"node_id":"node-1","member_user_ids":[]}]}`),
		json.RawMessage(`{"requirement_id":"req-1","assignments":[{"node_id":"node-1"}]}`),
		json.RawMessage(`{"requirement_id":"req-1","assignments":[{"node_id":"node-1","member_user_ids":null}]}`),
	} {
		if _, err := decodeAgentNodeAssignArguments(raw); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("raw=%s err=%v", raw, err)
		}
	}
}

func TestAssignNodesInvalidSecondUserStopsBeforeAnyMutation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLock(mock, now)
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id in \(\$1,\$2\).*order by id asc.*for update`).
		WithArgs("node-1", "node-2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`).
			AddRow("node-2", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1,\$2\).*order by id asc.*for share`).
		WithArgs("user-1", "user-missing").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "ACTIVE", now))

	_, err := logic.prepareAgentNodeAssignExecution(types.AgentNodeAssignArguments{
		RequirementID: "req-1",
		Assignments: []types.AgentNodeAssignment{
			{NodeID: "node-1", MemberUserIDs: []string{"user-1"}},
			{NodeID: "node-2", MemberUserIDs: []string{"user-missing"}},
		},
	})
	if !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesValidatesLockedStateBeforeMutation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	expectAgentNodeRequirementLockStatus(mock, now, "COMPLETED")
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id in \(\$1\).*order by id asc.*for update`).
		WithArgs("node-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))

	_, err := logic.prepareAgentNodeAssignExecution(types.AgentNodeAssignArguments{
		RequirementID: "req-1",
		Assignments:   []types.AgentNodeAssignment{{NodeID: "node-1", MemberUserIDs: []string{}}},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesAllowsExistingInactiveNonProjectMember(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRowsWithProject(now, "ACTIVE", "{}", "project-1"))
	mock.ExpectQuery(`(?is)select \* from "requirement_nodes".*id in \(\$1\).*order by id asc.*for update`).
		WithArgs("node-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "status", "role_id", "updated_at", "extra"}).
			AddRow("node-1", "req-1", "PENDING", "role-1", now, `{}`))
	mock.ExpectQuery(`(?is)select \* from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "status", "updated_at"}).AddRow("user-1", "INACTIVE", now))

	nodes, err := logic.prepareAgentNodeAssignExecution(types.AgentNodeAssignArguments{
		RequirementID: "req-1",
		Assignments:   []types.AgentNodeAssignment{{NodeID: "node-1", MemberUserIDs: []string{"user-1"}}},
	})
	if err != nil || nodes["node-1"] == nil {
		t.Fatalf("nodes=%+v err=%v", nodes, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesSecondNodeFailureRollsBackWholeBatchAndWritesFailedAudit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000071"
	secondErr := errors.New("second node update failed")
	mock.ExpectBegin()
	expectAgentNodeClearMemberSync(mock, "node-1", nil)
	expectAgentNodeRuntimeUpdate(mock, "node-1", nil)
	expectAgentNodeClearMemberSync(mock, "node-2", nil)
	expectAgentNodeRuntimeUpdate(mock, "node-2", secondErr)
	mock.ExpectRollback()
	expectAgentNodeAuditInsert(mock, "failed", actionID, sqlmock.NewResult(1, 1), nil)

	_, err := logic.withAgentActionTransaction(testAgentNodeAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.replaceAgentNodeMembers(agentNodeClearTestArguments(), agentNodeClearTestNodes(), "user-1", actionID)
	})
	if !errors.Is(err, secondErr) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesSucceededAuditFailureRollsBackBothNodes(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000072"
	auditErr := errors.New("audit insert failed")
	mock.ExpectBegin()
	for _, nodeID := range []string{"node-1", "node-2"} {
		expectAgentNodeClearMemberSync(mock, nodeID, nil)
		expectAgentNodeRuntimeUpdate(mock, nodeID, nil)
	}
	expectAgentNodeRequirementTouch(mock, nil)
	expectAgentNodeAuditInsert(mock, "succeeded", actionID, nil, auditErr)
	mock.ExpectRollback()
	expectAgentNodeAuditInsert(mock, "failed", actionID, sqlmock.NewResult(1, 1), nil)

	_, err := logic.withAgentActionTransaction(testAgentNodeAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.replaceAgentNodeMembers(agentNodeClearTestArguments(), agentNodeClearTestNodes(), "user-1", actionID)
	})
	if !errors.Is(err, ErrAgentAuditWrite) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesRealReplacementAndClearCommitWithAudit(t *testing.T) {
	logic, mock, closeDB := newAgentAuditTestLogic(t)
	defer closeDB()
	actionID := "act_1720000020000_00000000-0000-4000-8000-000000000073"
	mock.ExpectBegin()
	expectAgentNodeNonEmptyMemberSync(mock)
	expectAgentNodeRuntimeUpdateExact(mock, "node-1", "user-2", []string{"user-2", "user-3"})
	expectAgentNodeClearMemberSync(mock, "node-2", nil)
	expectAgentNodeRuntimeUpdateExact(mock, "node-2", nil, []string{})
	expectAgentNodeRequirementTouch(mock, nil)
	expectAgentNodeAuditInsert(mock, "succeeded", actionID, sqlmock.NewResult(1, 1), nil)
	mock.ExpectCommit()

	result, err := logic.withAgentActionTransaction(testAgentNodeAuditMeta(actionID), func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		return tx.replaceAgentNodeMembers(agentNodeMixedTestArguments(), agentNodeClearTestNodes(), "user-1", actionID)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.ChangeRecords) != 2 {
		t.Fatalf("result=%+v", result)
	}
	resultMap, ok := result.Result.(map[string]any)
	if !ok {
		t.Fatalf("result=%#v", result.Result)
	}
	resultNodes, ok := resultMap["nodes"].([]map[string]any)
	if !ok || len(resultNodes) != 2 {
		t.Fatalf("nodes=%#v", resultMap["nodes"])
	}
	if resultNodes[0]["primary_assignee_user_id"] != "user-2" ||
		!reflect.DeepEqual(resultNodes[0]["before_member_user_ids"], []string{"user-1"}) ||
		!reflect.DeepEqual(resultNodes[0]["member_user_ids"], []string{"user-2", "user-3"}) {
		t.Fatalf("node-1=%#v", resultNodes[0])
	}
	if resultNodes[1]["primary_assignee_user_id"] != "" ||
		!reflect.DeepEqual(resultNodes[1]["before_member_user_ids"], []string{"user-2"}) ||
		len(resultNodes[1]["member_user_ids"].([]string)) != 0 {
		t.Fatalf("node-2=%#v", resultNodes[1])
	}
	if result.ChangeRecords[0].Field != "nodes.node-1.members" ||
		!reflect.DeepEqual(result.ChangeRecords[0].Before, []string{"user-1"}) ||
		!reflect.DeepEqual(result.ChangeRecords[0].After, []string{"user-2", "user-3"}) {
		t.Fatalf("change=%#v", result.ChangeRecords[0])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAssignNodesReplacementUsesStableFirstMemberAsPrimary(t *testing.T) {
	node := &model.RequirementNodes{AssigneeUserId: sql.NullString{String: "user-old", Valid: true}}
	schedules := replacementAgentNodeSchedules(
		[]lifecycleNodeSchedule{{AssigneeUserID: "user-old"}},
		[]string{"user-2", "user-3"},
	)
	applyPrimaryCardSchedule(node, schedules)
	if !node.AssigneeUserId.Valid || node.AssigneeUserId.String != "user-2" {
		t.Fatalf("assignee=%+v schedules=%+v", node.AssigneeUserId, schedules)
	}
}

func newAgentNodeSQLTestLogic(t *testing.T) (*AgentMCPLogic, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	conn := sqladapter.ModelConn(sqlx.NewSqlConnFromDB(db))
	svcCtx := &svc.ServiceContext{DefaultDB: gormDB}
	svcCtx.ModelStores = svc.NewModelStores(conn, gormDB)
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	return NewAgentMCPLogic(ctx, svcCtx), mock, func() { _ = db.Close() }
}

func expectAgentNodeRequirementLock(mock sqlmock.Sqlmock, now time.Time) {
	expectAgentNodeRequirementLockStatus(mock, now, "ACTIVE")
}

func expectAgentNodeRequirementLockStatus(mock sqlmock.Sqlmock, now time.Time, status string) {
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id = \$1 and deleted_at is null for update`).
		WithArgs("req-1").WillReturnRows(agentTestRequirementRows(now, status))
}

func agentTestRequirementRows(now time.Time, status string) *sqlmock.Rows {
	return agentTestRequirementRowsWithExtra(now, status, "{}")
}

func agentTestRequirementRowsWithExtra(now time.Time, status, extra string) *sqlmock.Rows {
	return agentTestRequirementRowsWithProject(now, status, extra, "")
}

func agentTestRequirementRowsWithProject(now time.Time, status, extra, projectID string) *sqlmock.Rows {
	// Keep sqlmock columns aligned with requirements_model_gen.go (info review,
	// translation, and per-client expected release dates).
	columns := strings.Split("id,requirement_no,project_id,pm_user_id,proposer_user_id,title,description,priority,status,current_phase_code,current_visible_node_id,expected_release_at,released_date,released_at,fe_expected_release_date,app_expected_release_date,server_expected_release_date,started_at,completed_at,terminated_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,template_id,template_name_snapshot,template_version_snapshot,business_id,lead_business_id,is_urgent,requires_translation,requirement_type,source_type,proposed_at,parent_requirement_id,terminate_reason,iteration_id,summary,info_review_client_types,info_review_complexity,info_review_requirement_type,info_review_sites", ",")
	values := make([]driver.Value, len(columns))
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = "req-1"
		case "requirement_no":
			values[index] = "REQ-1"
		case "project_id":
			if projectID != "" {
				values[index] = projectID
			}
		case "title", "description":
			values[index] = "value"
		case "priority":
			values[index] = "P1"
		case "status":
			values[index] = status
		case "current_phase_code":
			values[index] = "START"
		case "created_at", "updated_at":
			values[index] = now
		case "extra":
			values[index] = extra
		case "is_urgent":
			values[index] = false
		case "requirement_type", "source_type":
			values[index] = "PRODUCT"
		case "requires_translation":
			values[index] = false
		case "info_review_client_types":
			values[index] = []byte("{}")
		case "info_review_complexity", "info_review_requirement_type":
			values[index] = ""
		default:
			values[index] = nil
		}
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}

func agentTestNodeRows(now time.Time, id, phaseID, nodeCode, status string) *sqlmock.Rows {
	columns := strings.Split("id,requirement_id,requirement_phase_id,role_id,assignee_user_id,skill_id,node_code,title,description,node_type,status,sort_order,can_skip,skip_task_generation,prompt_template,input_context,output_summary,planned_start_at,planned_end_at,estimate_days,started_at,completed_at,created_at,updated_at,created_by,updated_by,deleted_at,extra,rollback_mark_type,default_task_rules", ",")
	values := make([]driver.Value, len(columns))
	for index, field := range columns {
		switch field {
		case "id":
			values[index] = id
		case "requirement_id":
			values[index] = "req-1"
		case "requirement_phase_id":
			values[index] = phaseID
		case "role_id":
			values[index] = ""
		case "node_code":
			values[index] = nodeCode
		case "title":
			values[index] = "Node " + nodeCode
		case "node_type":
			values[index] = "TASK"
		case "status":
			values[index] = status
		case "sort_order":
			values[index] = int64(1)
		case "can_skip":
			values[index] = false
		case "skip_task_generation":
			values[index] = false
		case "input_context", "output_summary", "extra":
			values[index] = "{}"
		case "created_at", "updated_at":
			values[index] = now
		default:
			values[index] = nil
		}
	}
	return sqlmock.NewRows(columns).AddRow(values...)
}

func testAgentNodeAuditMeta(actionID string) AgentAuditMeta {
	return AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.node.assign", Intent: "node.assign",
		ResourceType: "REQUIREMENT", ResourceID: "req-1", ActionType: "AGENT_NODE_ASSIGN",
		SourceApp: "agent-mcp", MCPClientID: "agent-orchestrator",
	}
}

type agentTestPhaseRow struct {
	id, code string
	order    int64
}

func agentTestPhaseRows(now time.Time, phases ...agentTestPhaseRow) *sqlmock.Rows {
	columns := strings.Split("id,requirement_id,owner_role_id,phase_code,phase_name,phase_order,status,progress_percent,started_at,completed_at,summary,created_at,updated_at,created_by,updated_by,deleted_at,extra", ",")
	rows := sqlmock.NewRows(columns)
	for _, phase := range phases {
		rows.AddRow(phase.id, "req-1", nil, phase.code, phase.code, phase.order, "active", float64(0), nil, nil, nil, now, now, nil, nil, nil, "{}")
	}
	return rows
}

func agentTestNodeMemberRows() *sqlmock.Rows {
	return sqlmock.NewRows(strings.Split("id,requirement_id,requirement_node_id,role_id,user_id,part_status,is_primary,sort_order,completed_at,completed_by_user_id,remark,created_at,updated_at,created_by,updated_by,deleted_at,extra", ","))
}

func agentTestUserRows(now time.Time, id string) *sqlmock.Rows {
	columns := strings.Split("id,user_key,username,avatar_url,department,status,last_login_at,created_at,updated_at,created_by,updated_by,deleted_at,extra", ",")
	return sqlmock.NewRows(columns).AddRow(id, id, "Agent User", nil, nil, "ACTIVE", nil, now, now, nil, nil, nil, "{}")
}

func expectAgentNodeEmptyArtifactList(mock sqlmock.Sqlmock, nodeID string) {
	columns := strings.Split("id,task_id,requirement_node_id,storage_object_id,format,mime_type,file_name,title,size_bytes,checksum_sha256,status,created_at,updated_at,created_by,updated_by,deleted_at,extra,work_item_id,artifact_type,artifact_kind,source_url,object_key,bucket", ",")
	mock.ExpectQuery(`(?is)select ta\.id,.*from "public"\."task_artifacts" ta.*where ta\.requirement_node_id = \$1.*order by ta\.created_at asc`).
		WithArgs(nodeID).WillReturnRows(sqlmock.NewRows(columns))
}

func expectAgentNodeAuditInsert(mock sqlmock.Sqlmock, status, actionID string, result driver.Result, insertErr error) {
	query := `insert into "public"."audit_logs" (resource_type, resource_id, action_type, actor_id, actor_name, actor_ip, prev_state, context, created_at) values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`
	expectation := mock.ExpectExec(regexp.QuoteMeta(query)).WithArgs(
		"REQUIREMENT", "req-1", "AGENT_NODE_ASSIGN", "user-1", nil, nil, "{}",
		agentAuditContextMatcher{status: status, actionID: actionID}, sqlmock.AnyArg(),
	)
	if insertErr != nil {
		expectation.WillReturnError(insertErr)
		return
	}
	expectation.WillReturnResult(result)
}

func agentNodeClearTestArguments() types.AgentNodeAssignArguments {
	return types.AgentNodeAssignArguments{
		RequirementID: "req-1",
		Assignments: []types.AgentNodeAssignment{
			{NodeID: "node-1", MemberUserIDs: []string{}},
			{NodeID: "node-2", MemberUserIDs: []string{}},
		},
	}
}

func agentNodeMixedTestArguments() types.AgentNodeAssignArguments {
	return types.AgentNodeAssignArguments{
		RequirementID: "req-1",
		Assignments: []types.AgentNodeAssignment{
			{NodeID: "node-1", MemberUserIDs: []string{"user-2", "user-3"}},
			{NodeID: "node-2", MemberUserIDs: []string{}},
		},
	}
}

func agentNodeClearTestNodes() map[string]*model.RequirementNodes {
	return map[string]*model.RequirementNodes{
		"node-1": {
			Id: "node-1", RequirementId: "req-1", RoleId: "role-1", Status: "PENDING",
			AssigneeUserId: sql.NullString{String: "user-1", Valid: true},
			Extra:          `{"lifecycle":{"cardId":"card-1","schedules":[{"assigneeUserId":"user-1"}]}}`,
		},
		"node-2": {
			Id: "node-2", RequirementId: "req-1", RoleId: "role-1", Status: "PENDING",
			AssigneeUserId: sql.NullString{String: "user-2", Valid: true},
			Extra:          `{"lifecycle":{"cardId":"card-2","schedules":[{"assigneeUserId":"user-2"}]}}`,
		},
	}
}

func expectAgentNodeClearMemberSync(mock sqlmock.Sqlmock, nodeID string, updateErr error) {
	expectation := mock.ExpectExec(`(?i)update "requirement_node_members" set .* where requirement_node_id = \$3 and deleted_at is null`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), nodeID)
	if updateErr != nil {
		expectation.WillReturnError(updateErr)
		return
	}
	expectation.WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectAgentNodeRuntimeUpdate(mock sqlmock.Sqlmock, nodeID string, updateErr error) {
	expectation := mock.ExpectExec(`(?i)update "public"\."requirement_nodes" set assignee_user_id = \$2.*where id = \$1`).
		WithArgs(
			nodeID, sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
		)
	if updateErr != nil {
		expectation.WillReturnError(updateErr)
		return
	}
	expectation.WillReturnResult(sqlmock.NewResult(0, 1))
}

type agentNodeExtraSchedulesMatcher struct {
	want []string
}

func (m agentNodeExtraSchedulesMatcher) Match(value driver.Value) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	extra := lifecycleNodeExtra{}
	if _, err := parseExtraBucket(raw, &extra); err != nil {
		return false
	}
	got := make([]string, 0, len(extra.Schedules))
	for _, schedule := range extra.Schedules {
		got = append(got, schedule.AssigneeUserID)
	}
	return reflect.DeepEqual(got, m.want)
}

func expectAgentNodeRuntimeUpdateExact(mock sqlmock.Sqlmock, nodeID string, assignee any, schedules []string) {
	mock.ExpectExec(`(?i)update "public"\."requirement_nodes" set assignee_user_id = \$2.*where id = \$1`).
		WithArgs(
			nodeID, assignee,
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(),
			agentNodeExtraSchedulesMatcher{want: schedules}, sqlmock.AnyArg(),
		).WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectAgentNodeNonEmptyMemberSync(mock sqlmock.Sqlmock) {
	mock.ExpectQuery(`(?i)select \* from "requirement_node_members" where .*requirement_node_id = \$1 and user_id = \$2 and role_id = \$3.*limit \$4`).
		WithArgs("node-1", "user-2", "role-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id", "requirement_id", "requirement_node_id", "role_id", "user_id", "is_primary", "sort_order", "created_at", "updated_at", "extra"}).
			AddRow("member-2", "req-1", "node-1", "role-1", "user-2", false, 1, time.Now(), time.Now(), "{}"))
	mock.ExpectExec(`(?i)update "requirement_node_members" set "is_primary"=\$1,"sort_order"=\$2,"updated_at"=\$3 where id = \$4`).
		WithArgs(true, 0, sqlmock.AnyArg(), "member-2").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`(?i)select \* from "requirement_node_members" where .*requirement_node_id = \$1 and user_id = \$2 and role_id = \$3.*limit \$4`).
		WithArgs("node-1", "user-3", "role-1", 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(`(?i)insert into "requirement_node_members" .*`).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`(?i)update "requirement_node_members" set .* where .*requirement_node_id = \$3.*not user_id in \(\$4,\$5\)`).
		WithArgs(sqlmock.AnyArg(), sqlmock.AnyArg(), "node-1", "user-2", "user-3").
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func expectAgentNodeRequirementTouch(mock sqlmock.Sqlmock, updateErr error) {
	expectation := mock.ExpectExec(`(?i)update "requirements" set "updated_at"=\$1,"updated_by"=\$2 where id = \$3`).
		WithArgs(sqlmock.AnyArg(), "user-1", "req-1")
	if updateErr != nil {
		expectation.WillReturnError(updateErr)
		return
	}
	expectation.WillReturnResult(sqlmock.NewResult(0, 1))
}
