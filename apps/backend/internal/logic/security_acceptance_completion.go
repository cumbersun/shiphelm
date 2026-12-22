package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

const securityAcceptanceTagName = "安全验收"

func validateSecurityAcceptanceCompletion(required, _ bool, information string) error {
	if required && strings.TrimSpace(information) == "" {
		return fmt.Errorf("security acceptance information is required")
	}
	return nil
}

func (s *WorkItemService) applySecurityAcceptanceCompletion(wi *model.WorkItems, req *types.PatchWorkItemRequest) error {
	if wi == nil || req == nil || req.Status == nil || *req.Status != "completed" || req.SecurityAcceptanceRequired == nil {
		return nil
	}
	if wi.WorkItemType != "requirement" || strings.TrimSpace(wi.RequirementNodeId) == "" {
		return nil
	}
	node, err := s.svcCtx.RequirementNodesModel.FindOne(s.ctx, wi.RequirementNodeId)
	if err != nil || node == nil {
		return nil
	}
	phase, err := s.svcCtx.RequirementPhasesModel.FindOne(s.ctx, node.RequirementPhaseId)
	if err != nil || phase == nil || !strings.EqualFold(strings.TrimSpace(phase.PhaseCode), "TEST") {
		return nil
	}
	if s.svcCtx.RequirementTagRepo == nil || s.svcCtx.TagRepo == nil || s.svcCtx.RequirementsModel == nil {
		return fmt.Errorf("security acceptance completion is not configured")
	}

	tags, err := s.svcCtx.RequirementTagRepo.ListByRequirementID(s.ctx, wi.RequirementId)
	if err != nil {
		return err
	}
	alreadyTagged := false
	oldTagIDs := make([]string, 0, len(tags))
	tagIDs := make([]string, 0, len(tags)+1)
	for _, tag := range tags {
		oldTagIDs = append(oldTagIDs, tag.ID)
		if tag.Code == "security_acceptance" || tag.Name == securityAcceptanceTagName {
			alreadyTagged = true
			continue
		}
		tagIDs = append(tagIDs, tag.ID)
	}
	info := ""
	if req.SecurityAcceptanceInfo != nil {
		info = *req.SecurityAcceptanceInfo
	}
	if err := validateSecurityAcceptanceCompletion(*req.SecurityAcceptanceRequired, alreadyTagged, info); err != nil {
		return err
	}
	if !*req.SecurityAcceptanceRequired {
		if !alreadyTagged {
			return nil
		}
		if err := s.svcCtx.RequirementTagRepo.Replace(s.ctx, wi.RequirementId, tagIDs, s.getCurrentUserID()); err != nil {
			return err
		}
		s.syncSecurityAcceptanceBusinessLines(wi.RequirementId, oldTagIDs, tagIDs)
		return nil
	}

	row, extra, err := NewLifecycleAPILogic(s.ctx, s.svcCtx).loadRequirementRow(wi.RequirementId)
	if err != nil {
		return err
	}
	extra.SecurityAcceptanceInfo = strings.TrimSpace(info)
	if err := NewLifecycleAPILogic(s.ctx, s.svcCtx).saveRequirementExtra(row, extra); err != nil {
		return err
	}
	row.UpdatedAt = time.Now()
	if err := s.svcCtx.RequirementsModel.Update(s.ctx, row); err != nil {
		return err
	}
	if alreadyTagged {
		return nil
	}
	spaceID, err := s.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(s.ctx, wi.RequirementId)
	if err != nil {
		return err
	}
	tag, err := s.svcCtx.TagRepo.FindVisibleByName(s.ctx, spaceID, securityAcceptanceTagName)
	if err != nil {
		return err
	}
	tagIDs = append(tagIDs, tag.ID)
	if err := s.svcCtx.RequirementTagRepo.Replace(s.ctx, wi.RequirementId, tagIDs, s.getCurrentUserID()); err != nil {
		return err
	}
	s.syncSecurityAcceptanceBusinessLines(wi.RequirementId, oldTagIDs, tagIDs)
	return nil
}

// syncSecurityAcceptanceBusinessLines keeps the collaboration business lines
// in sync when task completion adds or removes the security-acceptance tag.
func (s *WorkItemService) syncSecurityAcceptanceBusinessLines(requirementID string, oldTagIDs, newTagIDs []string) {
	if s == nil || s.svcCtx == nil {
		return
	}
	sync := NewTagBusinessSync(s.ctx, s.svcCtx.TagBusinessMappingModel, s.svcCtx.BusinessLinkRepo, s.svcCtx.RequirementsModel, s.svcCtx.DefaultDB)
	if err := sync.SyncBusinessLinesByTags(requirementID, oldTagIDs, newTagIDs); err != nil {
		LogSyncError(requirementID, "security-acceptance-completion", err)
	}
}
