package logic

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/types"
)

// 「角色协同确认」的 Agent 侧读写（2026-09-22 MCP 周审查第三轮 P0）。
//
// 写入一律回到人工那套 CollaborationAssessmentLogic.Confirm / Retry——
// 同一份校验、同一份存储、同一份标签投影，这里只负责两件事：
// 把人工形状翻成模型能用的形状，以及把 guard 五字段收成一个句柄。

const (
	agentCollaborationActionConfirm = "confirm"
	agentCollaborationActionRetry   = "retry"

	// agentConfirmHandlePrefix 让句柄自证身份：模型把别的 id 填进 confirm_handle 时，
	// 能直接告诉它"这不是句柄"，而不是解码失败后回一句笼统的参数错。
	agentConfirmHandlePrefix = "cch1_"
)

// agentConfirmHandlePayload 是句柄里装的东西，字段名压到一个字母——
// 这串要原样穿过模型的上下文，短一点省 token，反正它不该去读内容。
type agentConfirmHandlePayload struct {
	C string `json:"c"` // cycle_id
	R string `json:"r"` // round_id
	A string `json:"a"` // source artifact id
	K string `json:"k"` // source artifact checksum
	H string `json:"h"` // source content hash
}

func encodeAgentConfirmHandle(view *review.CollaborationAssessmentViewResponse) string {
	if view == nil || view.CurrentCycle == nil {
		return ""
	}
	payload := agentConfirmHandlePayload{
		C: strings.TrimSpace(view.CurrentCycle.CycleID),
		R: strings.TrimSpace(view.CurrentCycle.RoundID),
		A: strings.TrimSpace(view.Source.ArtifactID),
		K: strings.TrimSpace(view.Source.ArtifactChecksum),
		H: strings.TrimSpace(view.Source.ContentHash),
	}
	if payload.C == "" {
		return ""
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return agentConfirmHandlePrefix + base64.RawURLEncoding.EncodeToString(raw)
}

func decodeAgentConfirmHandle(handle string) (agentConfirmHandlePayload, error) {
	payload := agentConfirmHandlePayload{}
	trimmed := strings.TrimSpace(handle)
	if trimmed == "" {
		return payload, fmt.Errorf(
			"%w: this action requires confirm_handle; "+
				"call codrive.review.get on the same work item and pass its collaboration.confirm_handle back verbatim",
			ErrAgentValidation)
	}
	if !strings.HasPrefix(trimmed, agentConfirmHandlePrefix) {
		return payload, fmt.Errorf(
			"%w: confirm_handle %q is not a handle; it is the opaque string from "+
				"codrive.review.get collaboration.confirm_handle, not a work item or cycle id",
			ErrAgentValidation, trimmed)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(trimmed, agentConfirmHandlePrefix))
	if err != nil {
		return payload, fmt.Errorf(
			"%w: confirm_handle is corrupted; call codrive.review.get again for a fresh one",
			ErrAgentValidation)
	}
	if err := json.Unmarshal(raw, &payload); err != nil || strings.TrimSpace(payload.C) == "" {
		return payload, fmt.Errorf(
			"%w: confirm_handle is corrupted; call codrive.review.get again for a fresh one",
			ErrAgentValidation)
	}
	return payload, nil
}

// shapeAgentCollaborationReview 把人工视图翻成 Agent 形状。
func shapeAgentCollaborationReview(workItemID string, view *review.CollaborationAssessmentViewResponse) *types.AgentReviewView {
	shaped := &types.AgentReviewView{
		Kind:       "collaboration",
		WorkItemID: strings.TrimSpace(workItemID),
		// Findings / Items 对协同确认是空的，但不能省成 nil：契约里这两个是数组，
		// nil 序列化成 null，消费方按数组读会炸。
		Findings: []types.AgentReviewFinding{},
		Items:    []types.AgentReviewItem{},
	}
	if view == nil {
		return shaped
	}
	if strings.TrimSpace(view.WorkItemID) != "" {
		shaped.WorkItemID = strings.TrimSpace(view.WorkItemID)
	}
	collaboration := &types.AgentCollaborationView{
		RequirementID: strings.TrimSpace(view.RequirementID),
		Status:        strings.TrimSpace(view.Status),
		QualityStatus: strings.TrimSpace(view.QualityReview.Status),
		CanConfirm:    view.Permissions.CanConfirm,
		CanEdit:       view.Permissions.CanEdit,
		CanRetry:      view.Permissions.CanRetry,
		ConfirmHandle: encodeAgentConfirmHandle(view),
	}
	if view.CurrentCycle != nil {
		shaped.Round = types.AgentReviewRound{
			RoundNo: view.CurrentCycle.RoundNo,
			Status:  strings.TrimSpace(view.CurrentCycle.Status),
		}
	}
	if view.AIPrediction != nil {
		decisions := shapeAgentCollaborationDecisions(view.AIPrediction.Decisions)
		collaboration.AIPrediction = &decisions
		collaboration.NeedsDecision = agentCollaborationNeedsDecision(view.AIPrediction.Decisions)
	}
	if view.Confirmation != nil {
		decisions := shapeAgentCollaborationDecisions(view.Confirmation.ConfirmedValues)
		collaboration.Confirmed = &decisions
		collaboration.ConfirmedBy = strings.TrimSpace(view.Confirmation.ConfirmedBy["userId"])
		if view.Confirmation.ConfirmedAt != nil {
			collaboration.ConfirmedAt = view.Confirmation.ConfirmedAt.Format(time.RFC3339)
		}
	}
	if view.Error != nil {
		collaboration.FailureMessage = strings.TrimSpace(view.Error.Message)
	}
	shaped.Collaboration = collaboration
	return shaped
}

func shapeAgentCollaborationDecision(item review.CollaborationDecisionItem) types.AgentCollaborationDecision {
	shaped := types.AgentCollaborationDecision{
		Value:  strings.TrimSpace(item.Value),
		Reason: strings.TrimSpace(item.Reason),
	}
	if item.TagCode != nil {
		shaped.TagCode = strings.TrimSpace(*item.TagCode)
	}
	return shaped
}

func shapeAgentCollaborationDecisions(decisions review.CollaborationAIDecisions) types.AgentCollaborationDecisions {
	return types.AgentCollaborationDecisions{
		Promotion: shapeAgentCollaborationDecision(decisions.Promotion),
		TsNotificationForms: types.AgentCollaborationTSDecision{
			Values:   agentStringsOrEmpty(decisions.TsNotificationForms.Values),
			TagCodes: agentStringsOrEmpty(decisions.TsNotificationForms.TagCodes),
			Reason:   strings.TrimSpace(decisions.TsNotificationForms.Reason),
		},
		SeoAcceptance:         shapeAgentCollaborationDecision(decisions.SeoAcceptance),
		RiskAcceptance:        shapeAgentCollaborationDecision(decisions.RiskAcceptance),
		SecurityAcceptance:    shapeAgentCollaborationDecision(decisions.SecurityAcceptance),
		GatepayContractChange: shapeAgentCollaborationDecision(decisions.GatepayContractChange),
	}
}

func agentStringsOrEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// agentCollaborationNeedsDecision 列出 AI 给不出结论、必须由调用方显式给值的字段。
//
// 预测允许 pending，确认不允许（review.validateCollaborationValues 的 allowPending
// 两处传的就是 true / false）。不把这个差别提前摊开，模型只会照抄预测然后吃 409。
func agentCollaborationNeedsDecision(decisions review.CollaborationAIDecisions) []string {
	needs := []string{}
	single := []struct {
		field string
		value string
	}{
		{"promotion", decisions.Promotion.Value},
		{"seo_acceptance", decisions.SeoAcceptance.Value},
		{"risk_acceptance", decisions.RiskAcceptance.Value},
		{"security_acceptance", decisions.SecurityAcceptance.Value},
		{"gatepay_contract_change", decisions.GatepayContractChange.Value},
	}
	for _, item := range single {
		value := strings.TrimSpace(item.value)
		if value == "" || value == review.CollaborationValuePending {
			needs = append(needs, item.field)
		}
	}
	if len(decisions.TsNotificationForms.Values) == 0 {
		needs = append(needs, "ts_notification_forms")
	}
	return needs
}

// agentCollaborationDecisionValues 把「AI 预测 + 模型的改动」合成一份完整取值。
func agentCollaborationDecisionValues(
	base review.CollaborationAIDecisions,
	patch *types.AgentCollaborationDecisionPatch,
) review.CollaborationDecisionValues {
	values := review.CollaborationDecisionValues{
		Promotion:             strings.TrimSpace(base.Promotion.Value),
		TsNotificationForms:   append([]string(nil), base.TsNotificationForms.Values...),
		SeoAcceptance:         strings.TrimSpace(base.SeoAcceptance.Value),
		RiskAcceptance:        strings.TrimSpace(base.RiskAcceptance.Value),
		SecurityAcceptance:    strings.TrimSpace(base.SecurityAcceptance.Value),
		GatepayContractChange: strings.TrimSpace(base.GatepayContractChange.Value),
	}
	if patch == nil {
		return values
	}
	if patch.Promotion != nil {
		values.Promotion = strings.TrimSpace(*patch.Promotion)
	}
	if patch.SeoAcceptance != nil {
		values.SeoAcceptance = strings.TrimSpace(*patch.SeoAcceptance)
	}
	if patch.RiskAcceptance != nil {
		values.RiskAcceptance = strings.TrimSpace(*patch.RiskAcceptance)
	}
	if patch.SecurityAcceptance != nil {
		values.SecurityAcceptance = strings.TrimSpace(*patch.SecurityAcceptance)
	}
	if patch.GatepayContractChange != nil {
		values.GatepayContractChange = strings.TrimSpace(*patch.GatepayContractChange)
	}
	if patch.TsNotificationForms != nil {
		forms := make([]string, 0, len(*patch.TsNotificationForms))
		for _, form := range *patch.TsNotificationForms {
			forms = append(forms, strings.TrimSpace(form))
		}
		values.TsNotificationForms = forms
	}
	return values
}

// agentCollaborationPendingFields 找出合并后仍是 pending / 空的字段。
// 交给人工校验也会拦下来，但那句 "promotion is required" 不会告诉模型
// 「这是 AI 没定、你得自己定」——提前拦一道，把话说全。
func agentCollaborationPendingFields(values review.CollaborationDecisionValues) []string {
	pending := []string{}
	single := []struct {
		field string
		value string
	}{
		{"promotion", values.Promotion},
		{"seo_acceptance", values.SeoAcceptance},
		{"risk_acceptance", values.RiskAcceptance},
		{"security_acceptance", values.SecurityAcceptance},
		{"gatepay_contract_change", values.GatepayContractChange},
	}
	for _, item := range single {
		value := strings.TrimSpace(item.value)
		if value == "" || value == review.CollaborationValuePending {
			pending = append(pending, item.field)
		}
	}
	if len(values.TsNotificationForms) == 0 {
		pending = append(pending, "ts_notification_forms")
	}
	return pending
}

// actOnAgentCollaboration 执行 confirm / retry。
func (l *AgentMCPLogic) actOnAgentCollaboration(
	workItemID string,
	request *types.AgentReviewActRequest,
) (*types.AgentReviewActResult, error) {
	action := strings.TrimSpace(request.Action)
	if action != agentCollaborationActionConfirm && action != agentCollaborationActionRetry {
		return nil, fmt.Errorf(
			"%w: action %q is not supported on a collaboration assessment (角色协同确认); "+
				"use %q to confirm the six role decisions, or %q to re-run a failed AI prediction",
			ErrAgentValidation, action, agentCollaborationActionConfirm, agentCollaborationActionRetry)
	}
	handle, err := decodeAgentConfirmHandle(request.ConfirmHandle)
	if err != nil {
		return nil, err
	}
	collaboration := NewCollaborationAssessmentLogic(l.ctx, l.svcCtx)
	if action == agentCollaborationActionRetry {
		if _, err := collaboration.Retry(workItemID, review.CollaborationRetryRequest{
			CycleID:                handle.C,
			SourceArtifactID:       handle.A,
			SourceArtifactChecksum: handle.K,
		}); err != nil {
			return nil, agentReviewError(err)
		}
		return &types.AgentReviewActResult{
			WorkItemID: workItemID,
			Action:     action,
			// 重跑是异步的：如实回 accepted，回 succeeded 会让模型把"已排队"
			// 当成"已经有新预测了"，转头就去读旧结果。与 confirm_all 同口径。
			Status: "accepted",
		}, nil
	}

	// confirm：先读一次当前视图拿 AI 预测作底，再盖上模型给的改动。
	current, err := collaboration.Get(workItemID)
	if err != nil {
		return nil, agentReviewError(err)
	}
	if current.AIPrediction == nil {
		return nil, fmt.Errorf(
			"%w: this collaboration assessment has no AI prediction yet (status %q); "+
				"nothing can be confirmed until it finishes",
			ErrAgentBusinessRule, strings.TrimSpace(current.Status))
	}
	values := agentCollaborationDecisionValues(current.AIPrediction.Decisions, request.Decisions)
	if pending := agentCollaborationPendingFields(values); len(pending) > 0 {
		return nil, fmt.Errorf(
			"%w: the AI could not decide %s, and confirmation does not accept \"pending\"; "+
				"pass an explicit value for each of them in decisions",
			ErrAgentValidation, strings.Join(pending, ", "))
	}
	if _, err := collaboration.Confirm(workItemID, review.CollaborationConfirmRequest{
		CycleID:                handle.C,
		RoundID:                handle.R,
		SourceArtifactID:       handle.A,
		SourceArtifactChecksum: handle.K,
		SourceContentHash:      handle.H,
		Decisions:              values,
	}); err != nil {
		return nil, agentReviewError(err)
	}
	return &types.AgentReviewActResult{
		WorkItemID: workItemID,
		Action:     action,
		// confirmed 而不是笼统的 succeeded：与同族的 applied / accepted 一个口径，
		// 并且把"已落库"和异步的 accepted 区分开。
		Status: "confirmed",
	}, nil
}
