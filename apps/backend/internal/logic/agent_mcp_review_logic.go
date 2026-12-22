package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

var (
	// ErrAgentReviewStale 轮次或最终产物已经变了，本次请求算在旧状态上。
	ErrAgentReviewStale = errors.New("review round or artifact changed since it was read")
	// ErrAgentNotAReviewWorkItem 这个工作项存在也看得见，只是它不是审查类工作项。
	ErrAgentNotAReviewWorkItem = errors.New("work item is not a review work item")
)

// Agent 侧的审查动作。与人工接口的差别不在能力，在**谁来算乐观锁**：
// 人工接口要求请求体里带 cycleId / roundId / expectedArtifactId / expectedChecksum
// 四个字段，缺一即 400，而它们每轮都在变、模型绝对猜不出——让模型抄这四个值，
// 结果只会是抄错或抄旧。这里改成服务端从同一次 GET 现算，工具只传 work_item 与 finding_id。
const (
	agentReviewActionApply         = "apply_finding"
	agentReviewActionNotApplicable = "mark_not_applicable"
	agentReviewActionConfirmAll    = "confirm_all"
	agentReviewActionRetry         = "retry"
)

// GetReview 按工作项类型分流到两种审查，模型只认 work_item 一个入参。
//
// 平台里有两套审查（需求信息审查 / 需求质量审查），两个模块、两套接口。
// 对模型来说意图只有一个——"看这个工作项的审查结果"，让它先分辨自己面对的是哪个模块，
// 等于凭空多一个猜错点。分流放在服务端。
func (l *AgentMCPLogic) GetReview(workItemRef string) (*types.AgentReviewView, error) {
	// REQ-3774 A：双接受 uuid 与 WI-123。
	workItemID, err := l.resolveAgentWorkItemRef(workItemRef)
	if err != nil {
		return nil, err
	}
	if workItemID == "" {
		return nil, ErrAgentValidation
	}
	reviewType, err := l.agentReviewType(workItemID)
	if err != nil {
		return nil, err
	}
	switch reviewType {
	case review.TypeRequirementQuality:
		view, err := NewRequirementQualityReviewLogic(l.ctx, l.svcCtx).Get(workItemID)
		if err != nil {
			return nil, err
		}
		shaped := shapeAgentQualityReview(view)
		shaped.WorkItemNo = l.agentWorkItemNo(shaped.WorkItemID)
		return shaped, nil
	case review.TypeRequirementInfo:
		view, err := NewRequirementReviewLogic(l.ctx, l.svcCtx).Get(workItemID)
		if err != nil {
			return nil, err
		}
		shaped := shapeAgentInfoReview(workItemID, view)
		shaped.WorkItemNo = l.agentWorkItemNo(shaped.WorkItemID)
		return shaped, nil
	case review.TypeRequirementCollaborationAssessment:
		// 「角色协同确认」是第三种审查类工作项（2026-09-22 第三轮 P0 补上读写）。
		view, err := NewCollaborationAssessmentLogic(l.ctx, l.svcCtx).Get(workItemID)
		if err != nil {
			return nil, agentReviewError(err)
		}
		shaped := shapeAgentCollaborationReview(workItemID, view)
		shaped.WorkItemNo = l.agentWorkItemNo(shaped.WorkItemID)
		return shaped, nil
	default:
		return nil, ErrAgentNotAReviewWorkItem
	}
}

// ActOnReview 执行一次审查处理动作。
//
// guard 四字段由服务端现算：先读一次当前 unit，把 cycle / round / 产物 id 与校验和
// 取出来交给人工那套 logic——与人的操作**共用同一份写入路径与同一份校验**，
// 不是绕过它。轮次或产物在读与写之间变了，人工路径会抛 QUALITY_SUBMIT_STALE，
// 这里映射成 REVIEW_STALE 交回给模型，让它重新 review.get 再来一次。
func (l *AgentMCPLogic) ActOnReview(workItemRef string, request *types.AgentReviewActRequest) (result *types.AgentReviewActResult, err error) {
	if request == nil {
		return nil, ErrAgentValidation
	}
	// REQ-3774 A：可读编号在每条成功分支上都要带。分支有七八条，
	// 逐个填迟早漏一个，而漏掉的那条会让"模型用 WI-123 发起的动作"退回不校验，
	// 所以在出口统一补一次。
	defer func() {
		if result != nil {
			result.WorkItemNo = l.agentWorkItemNo(result.WorkItemID)
		}
	}()
	// REQ-3774 A：双接受 uuid 与 WI-123。
	workItemID, err := l.resolveAgentWorkItemRef(workItemRef)
	if err != nil {
		return nil, err
	}
	if workItemID == "" {
		return nil, ErrAgentValidation
	}
	action := strings.TrimSpace(request.Action)
	findingID := strings.TrimSpace(request.FindingID)
	reason := strings.TrimSpace(request.Reason)

	reviewType, err := l.agentReviewType(workItemID)
	if err != nil {
		return nil, err
	}
	if reviewType == review.TypeRequirementInfo {
		// 信息审查的写侧（确认 / 重跑）本期不开放：它写的是需求字段本身，
		// 与"只应用 AI 已审阅补丁"这条边界不是一回事，等单独立项。
		//
		// 原因必须随错误一起给出去。只回一句 BUSINESS_RULE_BLOCKED，模型看到的是
		// "agent business rule blocked"——它不知道是入参错了、轮次过期了还是压根不支持，
		// 只会换个参数盲目重试。这与子需求 A 要治的是同一类病。
		return nil, fmt.Errorf(
			"%w: requirement info review has no agent write side in this version; "+
				"use codrive.review.get to read it, and handle confirm/retry on the page",
			ErrAgentBusinessRule)
	}
	if reviewType == review.TypeRequirementCollaborationAssessment {
		// 协同确认走自己的 confirm / retry，guard 由 confirm_handle 带（第三轮 P0）。
		return l.actOnAgentCollaboration(workItemID, &types.AgentReviewActRequest{
			Action:        action,
			ConfirmHandle: request.ConfirmHandle,
			Decisions:     request.Decisions,
		})
	}
	if reviewType != review.TypeRequirementQuality {
		return nil, ErrAgentNotAReviewWorkItem
	}

	quality := NewRequirementQualityReviewLogic(l.ctx, l.svcCtx)
	current, err := quality.Get(workItemID)
	if err != nil {
		return nil, err
	}

	switch action {
	case agentReviewActionApply:
		if findingID == "" {
			return nil, fmt.Errorf(
				"%w: action %q requires finding_id; read the ids from codrive.review.get findings[]",
				ErrAgentValidation, action)
		}
		// 幂等：这一条已经处理过就直接回报已应用，不重复写一遍正文。
		if resolved := agentResolvedFinding(current, findingID); resolved != "" {
			return &types.AgentReviewActResult{
				WorkItemID: workItemID, Action: action, FindingID: findingID,
				Status: "already_applied", ResolvedAs: resolved,
			}, nil
		}
		changes, err := agentFindingWritePlanChanges(current, findingID)
		if err != nil {
			return nil, err
		}
		// 补丁不由模型构造：只应用这条 finding 在审查阶段就算好的 writePlan。
		// 让模型自己拼 changes[] 等于让它改写 PRD 正文。
		if _, err := quality.Apply(workItemID, findingID, changes, agentQualityGuard(current)); err != nil {
			return nil, agentReviewError(err)
		}
		return &types.AgentReviewActResult{
			WorkItemID: workItemID, Action: action, FindingID: findingID, Status: "applied",
		}, nil

	case agentReviewActionNotApplicable:
		if findingID == "" || reason == "" {
			return nil, fmt.Errorf(
				"%w: action %q requires both finding_id and reason; "+
					"read the ids from codrive.review.get findings[]",
				ErrAgentValidation, action)
		}
		if resolved := agentResolvedFinding(current, findingID); resolved != "" {
			return &types.AgentReviewActResult{
				WorkItemID: workItemID, Action: action, FindingID: findingID,
				Status: "already_applied", ResolvedAs: resolved,
			}, nil
		}
		if _, err := quality.NotApplicable(workItemID, findingID, reason, agentQualityGuard(current)); err != nil {
			return nil, agentReviewError(err)
		}
		return &types.AgentReviewActResult{
			WorkItemID: workItemID, Action: action, FindingID: findingID, Status: "marked_not_applicable",
		}, nil

	case agentReviewActionConfirmAll:
		if _, err := quality.ConfirmAll(workItemID, agentQualityGuard(current)); err != nil {
			return nil, agentReviewError(err)
		}
		// 异步：人工接口返回 202。这里如实回 accepted 而不是 succeeded——
		// 回 succeeded 会让模型把"提交成功"当成"审查已通过"，然后直接往下走。
		return &types.AgentReviewActResult{WorkItemID: workItemID, Action: action, Status: "accepted"}, nil

	case agentReviewActionRetry:
		if _, err := quality.Retry(workItemID, agentQualityGuard(current)); err != nil {
			return nil, agentReviewError(err)
		}
		return &types.AgentReviewActResult{WorkItemID: workItemID, Action: action, Status: "accepted"}, nil

	default:
		return nil, fmt.Errorf("%w: unknown action %q; valid actions are %s, %s, %s, %s",
			ErrAgentValidation, action,
			agentReviewActionApply, agentReviewActionNotApplicable,
			agentReviewActionConfirmAll, agentReviewActionRetry)
	}
}

// agentQualityGuard 从刚读到的视图里现算乐观锁四字段。
func agentQualityGuard(view *review.QualityReviewViewResponse) review.QualityMutationGuard {
	guard := review.QualityMutationGuard{
		CycleID: strings.TrimSpace(view.CycleID),
		RoundID: strings.TrimSpace(view.CurrentRoundID),
	}
	if view.WorkingArtifact != nil {
		guard.ExpectedArtifactID = strings.TrimSpace(view.WorkingArtifact.ArtifactID)
		guard.ExpectedChecksum = strings.TrimSpace(view.WorkingArtifact.Checksum)
	}
	return guard
}

// agentReviewError 把人工路径的"轮次已变"错误翻成 Agent 契约里的 REVIEW_STALE。
func agentReviewError(err error) error {
	var reviewErr *review.Error
	if !errors.As(err, &reviewErr) {
		return err
	}
	switch reviewErr.Code {
	case "QUALITY_SUBMIT_STALE",
		// 协同确认的两个"读与写之间变了"：句柄里的轮次对不上、或 PRD 已被改过。
		// 两者的正确处置都是重新 review.get 拿新句柄，与 QUALITY_SUBMIT_STALE 同类。
		"COLLABORATION_CYCLE_STALE",
		"COLLABORATION_VERSION_STALE":
		return ErrAgentReviewStale
	}
	return err
}

// agentResolvedFinding 返回这条 finding 已经被处理成什么，没处理过返回空串。
func agentResolvedFinding(view *review.QualityReviewViewResponse, findingID string) string {
	for _, resolution := range view.Resolutions {
		if strings.TrimSpace(resolution.FindingID) == findingID {
			return strings.TrimSpace(resolution.Action)
		}
	}
	return ""
}

func agentFindingWritePlanChanges(view *review.QualityReviewViewResponse, findingID string) ([]review.QualityPatchChange, error) {
	if view.Review == nil {
		return nil, fmt.Errorf(
			"%w: this work item has no review round yet, so there is nothing to act on",
			ErrAgentValidation)
	}
	for _, finding := range view.Review.Findings {
		if strings.TrimSpace(finding.ID) != findingID {
			continue
		}
		return append([]review.QualityPatchChange(nil), finding.WritePlan.Changes...), nil
	}
	// 说清"这一轮里没有这条"，而不是笼统的参数错——findingID 每轮都会变，
	// 模型拿的很可能是上一轮读到的旧值，该做的是重新 review.get 而不是换个 id 再猜。
	return nil, fmt.Errorf(
		"%w: finding %q is not in the current review round (%d findings available); "+
			"call codrive.review.get again and use an id from its findings[]",
		ErrAgentValidation, findingID, len(view.Review.Findings))
}

// ActOnReviewWrite 是 review.act 的写信封入口：解 arguments、过写校验、落动作审计。
//
// 与其它 Agent 写动作同口径地包在 withAgentActionTransaction 里，为的是同一套
// 幂等重放与 action_id 契约。需要说清楚的是：审查的实际写入落在 Mongo 与对象存储，
// 不在这个 Postgres 事务里——事务保的是审计行与 Postgres 侧联动的一致性，
// 不是"整条审查处理可回滚"。这与 bug.remind（通知已发出去了）是同一类取舍。
func (l *AgentMCPLogic) ActOnReviewWrite(workItemID string, req *types.AgentReviewActWriteRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, ErrAgentValidation
	}
	arguments, err := decodeAgentReviewActArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// REQ-3774 A：两边都先解析成稳定 ID 再比对。必须在比对**之前**做——
	// 否则"path 给 uuid、arguments 给 WI-123"会被判成两者不一致。
	// 更要紧的是下面审计行的 ResourceID：那一列必须是稳定 ID，
	// 直接把 WI-123 写进去，审计就再也关联不回对象。
	if resolved, resolveErr := l.resolveAgentWorkItemRef(arguments.WorkItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.WorkItemID = resolved
	}
	if resolved, resolveErr := l.resolveAgentWorkItemRef(workItemID); resolveErr != nil {
		return nil, resolveErr
	} else {
		workItemID = resolved
	}
	if strings.TrimSpace(arguments.WorkItemID) != "" && strings.TrimSpace(arguments.WorkItemID) != strings.TrimSpace(workItemID) {
		return nil, ErrAgentValidation
	}
	if _, err := l.validateAgentWrite(req, "codrive.review.act"); err != nil {
		return nil, err
	}
	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.review.act", Intent: "review.act",
		ResourceType: "WORK_ITEM", ResourceID: strings.TrimSpace(workItemID), ActionType: "AGENT_REVIEW_ACT",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		result, err := tx.ActOnReview(workItemID, &types.AgentReviewActRequest{
			Action:        arguments.Action,
			FindingID:     arguments.FindingID,
			Reason:        arguments.Reason,
			ConfirmHandle: arguments.ConfirmHandle,
			Decisions:     arguments.Decisions,
		})
		if err != nil {
			return nil, err
		}
		changes := []types.AgentChangeRecord{{
			Field: "review." + result.Action, Before: nil, After: result.Status,
		}}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:        result,
			ResultRef:     "/api/agent/actions/" + req.MCPContext.ActionID + "/result",
			ChangeRecords: changes,
		}, nil
	})
}

func decodeAgentReviewActArguments(raw []byte) (types.AgentReviewActArguments, error) {
	arguments := types.AgentReviewActArguments{}
	if len(raw) == 0 {
		return arguments, ErrAgentValidation
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return arguments, ErrAgentValidation
	}
	arguments.Action = strings.TrimSpace(arguments.Action)
	arguments.FindingID = strings.TrimSpace(arguments.FindingID)
	arguments.Reason = strings.TrimSpace(arguments.Reason)
	arguments.WorkItemID = strings.TrimSpace(arguments.WorkItemID)
	arguments.ConfirmHandle = strings.TrimSpace(arguments.ConfirmHandle)
	return arguments, nil
}
