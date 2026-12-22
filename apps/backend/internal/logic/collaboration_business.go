package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
)

// collaborationBusiness owns current requirement values only. Historical review
// confirmations and Workflow receipts belong to their respective execution stores.
// Callers supply transaction-bound repositories when atomic writes are required.
type collaborationBusiness struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func (l *collaborationBusiness) read(requirementID string) (review.CollaborationAIDecisions, error) {
	var values review.CollaborationAIDecisions
	tags, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return values, err
	}
	applyCollaborationTags(tags, &values)
	return values, nil
}
func (l *collaborationBusiness) syncBusinessLines(requirementID string) error {
	tags, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return err
	}
	ids := make([]string, 0, len(tags))
	for _, tag := range tags {
		ids = append(ids, tag.ID)
	}
	return NewTagBusinessSync(l.ctx, l.svcCtx.TagBusinessMappingModel, l.svcCtx.BusinessLinkRepo, l.svcCtx.RequirementsModel, l.svcCtx.DefaultDB).RefreshBusinessLinesByTags(requirementID, ids)
}
func (l *collaborationBusiness) writeCollaborationTags(requirementID string, values review.CollaborationDecisionValues, strict bool) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.TagRepo == nil || l.svcCtx.RequirementTagRepo == nil || l.svcCtx.RequirementsModel == nil {
		return nil
	}
	current, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return err
	}
	spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirementID)
	if err != nil {
		return err
	}
	tags, _, err := l.svcCtx.TagRepo.List(l.ctx, repo.TagListFilter{SpaceID: spaceID, Limit: 1000})
	if err != nil {
		return err
	}
	wanted := review.ProjectConfirmDecisions(values)
	codes := append(append([]string(nil), wanted.TsNotificationForms.TagCodes...), collaborationDecisionTagCodes(wanted)...)
	wantedCodes := map[string]struct{}{}
	for _, code := range codes {
		wantedCodes[code] = struct{}{}
	}
	collaborationCodes := map[string]struct{}{
		review.CollaborationTagPromo: {}, review.CollaborationTagSEO: {}, review.CollaborationTagRisk: {}, review.CollaborationTagSecurity: {},
		review.CollaborationTagTSGroup: {}, review.CollaborationTagTSAnnouncement: {}, review.CollaborationTagTSHelpCenter: {}, review.CollaborationTagTSSpecialTraining: {},
		review.CollaborationTagGatepayL0: {}, review.CollaborationTagGatepayL1: {}, review.CollaborationTagGatepayL2: {},
	}
	ids := make([]string, 0, len(current)+len(codes))
	seen := map[string]struct{}{}
	for _, tag := range current {
		if tag.Code != "" {
			if _, isCollaboration := collaborationCodes[tag.Code]; isCollaboration {
				if _, wanted := wantedCodes[tag.Code]; !wanted {
					continue
				}
			}
		}
		seen[tag.ID] = struct{}{}
		ids = append(ids, tag.ID)
	}
	for _, code := range codes {
		for _, tag := range tags {
			if tag.Code == code {
				if _, ok := seen[tag.ID]; !ok {
					seen[tag.ID] = struct{}{}
					ids = append(ids, tag.ID)
				}
				break
			}
		}
	}
	if strict {
		selected := []repo.TagRecord{}
		available := map[string]bool{}
		for _, tag := range tags {
			if _, ok := wantedCodes[tag.Code]; ok {
				selected = append(selected, tag)
				available[tag.Code] = true
			}
		}
		for code := range wantedCodes {
			if !available[code] {
				return review.NewError(422, "COLLABORATION_TAG_MISSING", "缺少角色协同系统标签："+code, false)
			}
		}
		if err := NewTagLogic(l.ctx, l.svcCtx).validateRestrictedRequirementTags(requirementID, selected); err != nil {
			return err
		}
	}
	actorID, _ := GetUserIDFromCtx(l.ctx)
	return l.svcCtx.RequirementTagRepo.Replace(l.ctx, requirementID, ids, actorID)
}

func collaborationDecisionTagCodes(values review.CollaborationAIDecisions) []string {
	out := make([]string, 0, 5)
	for _, item := range []review.CollaborationDecisionItem{values.Promotion, values.SeoAcceptance, values.RiskAcceptance, values.SecurityAcceptance, values.GatepayContractChange} {
		if item.TagCode != nil {
			out = append(out, *item.TagCode)
		}
	}
	return out
}

func applyCollaborationTags(tags []repo.TagRecord, decisions *review.CollaborationAIDecisions) {
	has := map[string]bool{}
	for _, tag := range tags {
		if tag.Code != "" {
			has[tag.Code] = true
		}
	}
	decisions.Promotion.Value = boolDecision(has[review.CollaborationTagPromo])
	decisions.Promotion.TagCode = tagCodePtr(review.CollaborationTagPromo, has[review.CollaborationTagPromo])
	decisions.SeoAcceptance.Value = boolDecision(has[review.CollaborationTagSEO])
	decisions.SeoAcceptance.TagCode = tagCodePtr(review.CollaborationTagSEO, has[review.CollaborationTagSEO])
	decisions.RiskAcceptance.Value = boolDecision(has[review.CollaborationTagRisk])
	decisions.RiskAcceptance.TagCode = tagCodePtr(review.CollaborationTagRisk, has[review.CollaborationTagRisk])
	decisions.SecurityAcceptance.Value = boolDecision(has[review.CollaborationTagSecurity])
	decisions.SecurityAcceptance.TagCode = tagCodePtr(review.CollaborationTagSecurity, has[review.CollaborationTagSecurity])
	ts := []string{}
	for _, pair := range [][2]string{{review.CollaborationValueGroupMessage, review.CollaborationTagTSGroup}, {review.CollaborationValueAnnouncement, review.CollaborationTagTSAnnouncement}, {review.CollaborationValueHelpCenterDoc, review.CollaborationTagTSHelpCenter}, {review.CollaborationValueSpecialTraining, review.CollaborationTagTSSpecialTraining}} {
		if has[pair[1]] {
			ts = append(ts, pair[0])
		}
	}
	if len(ts) == 0 {
		ts = []string{review.CollaborationValueNone}
	}
	decisions.TsNotificationForms.Values = ts
	decisions.TsNotificationForms.TagCodes = tagCodesFromValues(ts, has)
	gate := review.CollaborationValueNotInvolved
	for _, pair := range [][2]string{{review.CollaborationValueL0, review.CollaborationTagGatepayL0}, {review.CollaborationValueL1, review.CollaborationTagGatepayL1}, {review.CollaborationValueL2, review.CollaborationTagGatepayL2}} {
		if has[pair[1]] {
			gate = pair[0]
			break
		}
	}
	decisions.GatepayContractChange.Value = gate
	decisions.GatepayContractChange.TagCode = review.TagCodeFor(review.CollaborationFieldGatepay, gate)
}

func boolDecision(ok bool) string {
	if ok {
		return review.CollaborationValueYes
	}
	return review.CollaborationValueNo
}
func tagCodePtr(code string, ok bool) *string {
	if !ok {
		return nil
	}
	return &code
}
func tagCodesFromValues(values []string, has map[string]bool) []string {
	out := []string{}
	for _, value := range values {
		if code := review.TagCodeFor(review.CollaborationFieldTS, value); code != nil && has[*code] {
			out = append(out, *code)
		}
	}
	return out
}
