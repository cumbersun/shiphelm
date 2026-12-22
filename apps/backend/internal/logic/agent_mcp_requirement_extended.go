package logic

import (
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

// agentRequirementContextSectionExtended 需求的"档案面"字段（REQ-3774 G-2 扩参）。
//
// 默认段回答的是"这条需求现在什么进展"；extended 回答的是"这条需求是什么、归谁、
// 跟谁有关"——业务线、迭代、标签、关联需求、父需求、模板、实际提出人、提出与发布日期、
// 终止原因、是否需翻译。写周报、盘点、按迭代/业务线归类这些事没有它一步都走不了。
//
// 不放进默认段：这一块十来个字段，多数请求用不到，塞进默认返回体等于每次都多付一份
// 上下文。**默认段的大小是产品承诺的一部分**——加了这个分段之后，不传 extended 的
// 返回体必须与加它之前逐字节一致。
const agentRequirementContextSectionExtended = "extended"

// loadAgentRequirementExtended 组装 extended 分段。
// 全部字段都来自同一次需求详情加载，不额外发查询。
func (l *AgentMCPLogic) loadAgentRequirementExtended(requirementID string) (*types.AgentRequirementExtended, error) {
	requirement, err := l.lifecycle.getRequirementWithOptions(requirementID, lifecycleRequirementDetailOptions{
		includeMembers: false,
	})
	if err != nil {
		return nil, err
	}
	if requirement == nil {
		return nil, nil
	}
	extended := shapeAgentRequirementExtended(requirement)
	names, err := l.lookupAgentRequirementExtendedNames(requirement)
	if err != nil {
		return nil, err
	}
	applyAgentRequirementExtendedNames(extended, names)
	return extended, nil
}

// agentRequirementExtendedNames 是 LifecycleRequirement 里只有 id 没有名字的那几个引用，
// 单独查回来的名称。2026-09-11 test 实测：lead_business / iteration / parent_requirement
// 都只给了一串 uuid——违反 PRD §11"id 必配名"，模型没法向用户复述在说哪条业务线、哪个迭代。
type agentRequirementExtendedNames struct {
	LeadBusinessName   string
	ParentBusinessID   string
	ParentBusinessName string
	IterationName      string
	ParentRequirement  *types.AgentRefView
}

func (l *AgentMCPLogic) lookupAgentRequirementExtendedNames(requirement *types.LifecycleRequirement) (agentRequirementExtendedNames, error) {
	names := agentRequirementExtendedNames{}
	if l == nil || l.svcCtx == nil || requirement == nil {
		return names, nil
	}
	if leadID := strings.TrimSpace(requirement.LeadBusinessID); leadID != "" && l.svcCtx.BusinessRepo != nil {
		lead, err := l.svcCtx.BusinessRepo.Get(l.ctx, leadID)
		if err == nil {
			names.LeadBusinessName = strings.TrimSpace(lead.Name)
			if parentID := strings.TrimSpace(lead.ParentID); parentID != "" {
				names.ParentBusinessID = parentID
				if parent, parentErr := l.svcCtx.BusinessRepo.Get(l.ctx, parentID); parentErr == nil {
					names.ParentBusinessName = strings.TrimSpace(parent.Name)
				}
			}
		} else if !isNotFoundLookupError(err) {
			return names, err
		}
	}
	if requirement.IterationID != nil && l.svcCtx.DefaultDB != nil {
		if iterationID := strings.TrimSpace(*requirement.IterationID); iterationID != "" {
			var iteration model.Iteration
			err := l.svcCtx.DefaultDB.WithContext(l.ctx).
				Where("id = ? AND deleted_at IS NULL", iterationID).
				Limit(1).Find(&iteration).Error
			if err != nil {
				return names, err
			}
			names.IterationName = strings.TrimSpace(iteration.Name)
		}
	}
	if requirement.ParentRequirementId != nil && l.svcCtx.RequirementsModel != nil {
		if parentID := strings.TrimSpace(*requirement.ParentRequirementId); parentID != "" {
			parent, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, parentID)
			if err == nil && parent != nil {
				names.ParentRequirement = agentTitledRef(parent.Id, parent.RequirementNo, parent.Title)
			} else if err != nil && !errors.Is(err, model.ErrNotFound) {
				return names, err
			}
		}
	}
	return names, nil
}

// applyAgentRequirementExtendedNames 把查回来的名字填进引用里；查不到的保持原样（只有 id），
// 不编造。父业务线原本只有名字没有 id，这里一并把 id 补上。
func applyAgentRequirementExtendedNames(extended *types.AgentRequirementExtended, names agentRequirementExtendedNames) {
	if extended == nil {
		return
	}
	if extended.LeadBusiness != nil && extended.LeadBusiness.Name == "" {
		extended.LeadBusiness.Name = names.LeadBusinessName
	}
	if names.ParentBusinessID != "" || names.ParentBusinessName != "" {
		parentName := names.ParentBusinessName
		if parentName == "" && extended.ParentBusiness != nil {
			parentName = extended.ParentBusiness.Name
		}
		extended.ParentBusiness = agentUserRef(names.ParentBusinessID, parentName)
	}
	if extended.Iteration != nil && extended.Iteration.Name == "" {
		extended.Iteration.Name = names.IterationName
	}
	if names.ParentRequirement != nil {
		extended.ParentRequirement = names.ParentRequirement
	}
}

func isNotFoundLookupError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, model.ErrNotFound) || errors.Is(err, gorm.ErrRecordNotFound) {
		return true
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}

func shapeAgentRequirementExtended(requirement *types.LifecycleRequirement) *types.AgentRequirementExtended {
	extended := &types.AgentRequirementExtended{
		// 每个 id 都配名字：光给一串 uuid，模型没法向用户复述自己在说哪条业务线。
		// LifecycleRequirement 只带发起业务线的名字；主导业务线、迭代、父需求的名字
		// 由 loadAgentRequirementExtended 另查后用 applyAgentRequirementExtendedNames 补上。
		// business=发起业务线，lead_business=主导业务线（顶层 requirement.business 以主导优先）。
		Business:                 agentUserRef(requirement.BusinessID, requirement.BusinessName),
		LeadBusiness:             agentUserRef(requirement.LeadBusinessID, ""),
		ParentBusiness:           agentUserRef("", requirement.ParentBusinessName),
		Project:                  agentUserRef(requirement.ProjectID, requirement.ProjectName),
		Template:                 agentUserRef(requirement.TemplateID, requirement.TemplateName),
		Tags:                     make([]types.AgentTagOption, 0, len(requirement.Tags)),
		RelatedRequirements:      make([]types.AgentRefView, 0, len(requirement.RelatedRequirements)),
		InfoReviewSites:          requirement.InfoReviewSites,
		CollaborationBusinessIDs: requirement.BusinessIDs,
		RequiresTranslation:      requirement.RequiresTranslation,
		ExpectedGoLive:           agentStringValue(requirement.ExpectedGoLive),
		ReleasedDate:             agentStringValue(requirement.ReleasedDate),
		ProposedAt:               agentExtendedUnix(requirement.ProposedAt),
		TerminatedAt:             agentExtendedUnix(requirement.TerminatedAt),
	}
	if info := requirement.RegionalInfo; info != nil {
		extended.RegionalCollaborationTeam = agentStringValue(info.CollaborationTeam)
		extended.RegionalOperations = agentStringValue(info.Operations)
		extended.RegionalSource = agentStringValue(info.Source)
		extended.RegionalPublicity = agentStringValue(info.Publicity)
	}
	if requirement.IterationID != nil {
		extended.Iteration = agentUserRef(strings.TrimSpace(*requirement.IterationID), "")
	}
	if requirement.ActualProposer != nil {
		extended.ActualProposer = strings.TrimSpace(*requirement.ActualProposer)
	}
	if requirement.TerminateReason != nil {
		extended.TerminateReason = strings.TrimSpace(*requirement.TerminateReason)
	}
	if requirement.ParentRequirementId != nil {
		extended.ParentRequirement = agentTitledRef(strings.TrimSpace(*requirement.ParentRequirementId), "", "")
	}
	for _, tag := range requirement.Tags {
		extended.Tags = append(extended.Tags, types.AgentTagOption{
			Code: strings.TrimSpace(tag.Code),
			Name: strings.TrimSpace(tag.Name),
			Kind: strings.TrimSpace(tag.Kind),
		})
	}
	for _, related := range requirement.RelatedRequirements {
		if ref := agentTitledRef(related.ID, related.RequirementNo, related.Title); ref != nil {
			extended.RelatedRequirements = append(extended.RelatedRequirements, *ref)
		}
	}
	return extended
}

func agentExtendedUnix(value *int64) string {
	if value == nil || *value <= 0 {
		return ""
	}
	return time.Unix(*value, 0).UTC().Format(time.RFC3339)
}
