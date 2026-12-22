package logic

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

var agentBugRemindableStatuses = map[string]struct{}{
	types.BugStatusNew:       {},
	types.BugStatusHandling:  {},
	types.BugStatusReopened:  {},
	types.BugStatusSuspended: {},
}

var agentBugRemindSeverityRank = map[string]int{
	types.BugSeverityBlocker:  0,
	types.BugSeverityCritical: 1,
	types.BugSeverityMajor:    2,
	types.BugSeverityMinor:    3,
	types.BugSeverityTrivial:  4,
}

func decodeAgentBugRemindArguments(raw json.RawMessage) (types.AgentBugRemindArguments, error) {
	var arguments types.AgentBugRemindArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.BugID = strings.TrimSpace(arguments.BugID)
	arguments.Note = strings.TrimSpace(arguments.Note)
	if arguments.BugID == "" {
		return arguments, fmt.Errorf("%w: bug_id is required", ErrAgentValidation)
	}
	return arguments, nil
}

func normalizeAgentBugRemindCandidateRequest(req *types.AgentBugRemindCandidateRequest) (*types.AgentBugRemindCandidateRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	normalized := *req
	normalized.RequirementID = strings.TrimSpace(normalized.RequirementID)
	if normalized.RequirementID == "" {
		return nil, fmt.Errorf("%w: requirement_id is required", ErrAgentValidation)
	}
	return &normalized, nil
}

func (l *AgentMCPLogic) ListBugRemindCandidates(req *types.AgentBugRemindCandidateRequest) (*types.AgentBugRemindCandidateResponse, error) {
	normalized, err := normalizeAgentBugRemindCandidateRequest(req)
	if err != nil {
		return nil, err
	}
	// 与 requirement.context / activity.list 保持同一口径：requirement_id 也接受
	// REQ-XXXX 与纯数字。同一个字段名在不同工具里时灵时不灵，是模型最容易踩的坑——
	// 2026-09-02 实测这几个入口传编号会直接 500 并回显 SQL 错误。
	if resolved, resolveErr := l.resolveAgentRequirementRef(normalized.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		normalized.RequirementID = resolved
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	bugs, err := l.SearchBugs(&types.AgentBugSearchRequest{
		RequirementID: normalized.RequirementID,
		Statuses: []string{
			types.BugStatusNew,
			types.BugStatusHandling,
			types.BugStatusReopened,
			types.BugStatusSuspended,
		},
	})
	if err != nil {
		return nil, err
	}
	items := buildAgentBugRemindCandidates(bugs.Items, actorID)
	return &types.AgentBugRemindCandidateResponse{Items: items, Total: len(items)}, nil
}

func (l *AgentMCPLogic) remindAgentBugWithPlatformLogic(id string, req *types.RemindBugReq) (*types.RemindBugData, error) {
	if l.bugRemindOverride != nil {
		return l.bugRemindOverride(id, req)
	}
	bugLogic := NewBugLogic(l.ctx, l.svcCtx)
	if l.lifecycle != nil {
		bugLogic.afterCommit = l.lifecycle.afterCommit
	}
	return bugLogic.RemindBug(id, req)
}

func (l *AgentMCPLogic) RemindBug(id string, req *types.AgentBugRemindRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentBugRemindArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 同 UpdateBug：解析 + 路径比对走统一入口，且排在审计 meta 之前。
	resolvedBugID, bugNo, resolveErr := l.resolveAgentBugWriteRef(id, arguments.BugID)
	if resolveErr != nil {
		return nil, resolveErr
	}
	arguments.BugID = resolvedBugID
	if _, err := l.validateAgentWrite(req, "codrive.bug.remind"); err != nil {
		return nil, err
	}
	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.bug.remind", Intent: "bug.remind",
		ResourceType: "BUG", ResourceID: arguments.BugID, ActionType: "AGENT_BUG_REMIND",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		result, err := tx.remindAgentBugWithPlatformLogic(arguments.BugID, &types.RemindBugReq{Note: arguments.Note})
		if err != nil {
			return nil, err
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result: map[string]any{
				// bug_no 一并带回：写结果契约要按"稳定 ID 或编号"任一命中判定，
				// 否则请求给编号、响应给 uuid 会被判成不匹配（同族缺陷已犯过五次）。
				// 调用方本来就给 uuid 时这里是空串——那种情况按 id 逐字比对本来就成立。
				"bug_id": arguments.BugID, "bug_no": bugNo, "sent": result.Sent,
				"target_user_id": result.TargetUserId, "target_user_name": result.TargetUserName,
			},
			ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: []types.AgentChangeRecord{{
				Field: "bug.remind", Before: nil, After: result.TargetUserName,
			}},
		}, nil
	})
}

func buildAgentBugRemindCandidates(items []types.AgentBugListItem, actorID string) []types.AgentBugRemindCandidateItem {
	candidates := make([]types.AgentBugRemindCandidateItem, 0, len(items))
	for _, item := range items {
		if _, ok := agentBugRemindableStatuses[item.Status]; !ok || !hasAgentBugRemindableAssignee(item.Assignees, actorID) {
			continue
		}
		candidates = append(candidates, types.AgentBugRemindCandidateItem{
			BugID: item.ID, BugNo: item.BugNo, Title: item.Title,
			Severity: item.Severity, SeverityLabel: item.SeverityLabel,
			Status: item.Status, StatusLabel: item.StatusLabel,
			Assignees: item.Assignees, CreatedAt: item.CreatedAt,
		})
	}
	sort.SliceStable(candidates, func(left, right int) bool {
		leftRank := agentBugRemindRank(candidates[left].Severity)
		rightRank := agentBugRemindRank(candidates[right].Severity)
		if leftRank != rightRank {
			return leftRank < rightRank
		}
		leftCreated, leftErr := time.Parse(time.RFC3339, candidates[left].CreatedAt)
		rightCreated, rightErr := time.Parse(time.RFC3339, candidates[right].CreatedAt)
		if leftErr == nil && rightErr == nil && !leftCreated.Equal(rightCreated) {
			return leftCreated.Before(rightCreated)
		}
		if candidates[left].CreatedAt != candidates[right].CreatedAt {
			return candidates[left].CreatedAt < candidates[right].CreatedAt
		}
		return candidates[left].BugID < candidates[right].BugID
	})
	return candidates
}

func agentBugRemindRank(severity string) int {
	if rank, ok := agentBugRemindSeverityRank[severity]; ok {
		return rank
	}
	return len(agentBugRemindSeverityRank)
}

func hasAgentBugRemindableAssignee(assignees []types.AssigneeInfo, actorID string) bool {
	actorID = strings.TrimSpace(actorID)
	for _, assignee := range assignees {
		userID := strings.TrimSpace(assignee.UserId)
		if userID != "" && userID != actorID {
			return true
		}
	}
	return false
}
