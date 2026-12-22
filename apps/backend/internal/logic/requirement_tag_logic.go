package logic

import (
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

var (
	ErrRequirementNotFound       = errors.New("requirement not found")
	ErrRequirementCustomTagLimit = errors.New("自定义标签最多 10 个")
)

type RequirementInteractionPolicyView struct {
	IsControlledBusinessLine bool     `json:"isControlledBusinessLine"`
	DisabledTagCodes         []string `json:"disabledTagCodes"`
	HiddenDecisionCodes      []string `json:"hiddenDecisionCodes"`
}

func (l *TagLogic) GetRequirementInteractionPolicy(requirementID string) (*RequirementInteractionPolicyView, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	var leadBusinessID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT coalesce(lead_business_id::text, '') FROM requirements WHERE id = ? AND deleted_at IS NULL`, strings.TrimSpace(requirementID)).Scan(&leadBusinessID).Error; err != nil {
		return nil, err
	}
	policy := l.svcCtx.Conf().RequirementInteractionPolicy
	controlledID := policy.NormalizedControlledBusinessLineID()
	isControlled := controlledID == "" || strings.TrimSpace(leadBusinessID) == controlledID
	view := &RequirementInteractionPolicyView{IsControlledBusinessLine: isControlled, DisabledTagCodes: []string{}, HiddenDecisionCodes: []string{}}
	if !isControlled {
		view.DisabledTagCodes = append(view.DisabledTagCodes, policy.RestrictedTagCodes...)
		if policy.HideGatePayOutsideControlledBusinessLine {
			view.HiddenDecisionCodes = []string{"gatepayContractChange"}
		}
	}
	return view, nil
}

func (l *TagLogic) PutRequirementTags(requirementID string, names []string) (*types.RequirementTagsResponse, error) {
	if err := l.requireRepo(); err != nil {
		return nil, err
	}
	if l.svcCtx.RequirementTagRepo == nil || l.svcCtx.RequirementsModel == nil {
		return nil, errors.New("database not configured")
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil, ErrRequirementNotFound
	}
	row, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, requirementID)
	if err != nil {
		if model.IsNotFound(err) {
			return nil, ErrRequirementNotFound
		}
		return nil, err
	}
	if row == nil || row.DeletedAt.Valid {
		return nil, ErrRequirementNotFound
	}
	// 标签与需求字段使用相同的可修改权限和终态限制；在解析名称之前校验，
	// 避免拒绝的写入仍然创建标签字典记录。
	if err := NewLifecycleAPILogic(l.ctx, l.svcCtx).ensureRequirementModifiableRow(requirementID, row); err != nil {
		return nil, err
	}
	spaceID, err := l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, requirementID)
	if err != nil {
		if model.IsNotFound(err) {
			return nil, ErrRequirementNotFound
		}
		return nil, err
	}
	resolved, err := l.resolveNamesToTags(spaceID, names)
	if err != nil {
		return nil, err
	}
	if err := l.validateRestrictedRequirementTags(requirementID, resolved); err != nil {
		return nil, err
	}
	tagIDs := make([]string, 0, len(resolved))
	for _, row := range resolved {
		tagIDs = append(tagIDs, row.ID)
	}
	// 自动同步协作业务线：Replace 前查旧标签算差集
	oldTags, _ := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	oldTagIDList := make([]string, 0, len(oldTags))
	for _, t := range oldTags {
		oldTagIDList = append(oldTagIDList, t.ID)
	}
	if err := l.svcCtx.RequirementTagRepo.Replace(l.ctx, requirementID, tagIDs, l.currentUserID()); err != nil {
		return nil, err
	}
	l.syncBusinessLines(requirementID, oldTagIDList, tagIDs)
	current, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}
	return &types.RequirementTagsResponse{Tags: tagsOrEmpty(current)}, nil
}

var ErrRequirementTagDisabled = errors.New("tag is disabled for this requirement business line")

func (l *TagLogic) validateRestrictedRequirementTags(requirementID string, tags []repo.TagRecord) error {
	policy := l.svcCtx.Conf().RequirementInteractionPolicy
	controlledID := policy.NormalizedControlledBusinessLineID()
	if controlledID == "" || len(policy.RestrictedTagCodes) == 0 {
		return nil
	}
	var leadBusinessID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT coalesce(lead_business_id::text, '') FROM requirements WHERE id = ? AND deleted_at IS NULL`, requirementID).Scan(&leadBusinessID).Error; err != nil {
		return err
	}
	if strings.TrimSpace(leadBusinessID) == controlledID {
		return nil
	}
	restricted := map[string]struct{}{}
	for _, code := range policy.RestrictedTagCodes {
		restricted[strings.TrimSpace(code)] = struct{}{}
	}
	for _, tag := range tags {
		if _, ok := restricted[tag.Code]; ok {
			return ErrRequirementTagDisabled
		}
	}
	return nil
}

func (l *TagLogic) RemoveRestrictedRequirementTags(requirementID, leadBusinessID string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil {
		return nil
	}
	policy := l.svcCtx.Conf().RequirementInteractionPolicy
	controlledID := policy.NormalizedControlledBusinessLineID()
	if controlledID == "" || strings.TrimSpace(leadBusinessID) == controlledID || len(policy.RestrictedTagCodes) == 0 {
		return nil
	}
	current, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return err
	}
	restricted := make(map[string]struct{}, len(policy.RestrictedTagCodes))
	for _, code := range policy.RestrictedTagCodes {
		restricted[strings.TrimSpace(code)] = struct{}{}
	}
	ids := make([]string, 0, len(current))
	for _, tag := range current {
		if _, blocked := restricted[tag.Code]; !blocked {
			ids = append(ids, tag.ID)
		}
	}
	return l.svcCtx.RequirementTagRepo.Replace(l.ctx, requirementID, ids, l.currentUserID())
}
func (l *TagLogic) preserveConfirmedCollaborationTags(requirementID string, tagIDs []string) ([]string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return tagIDs, nil
	}
	var protected []string
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
        SELECT rt.tag_id FROM requirement_tags rt
        JOIN tags t ON t.id = rt.tag_id AND t.deleted_at IS NULL
        WHERE rt.requirement_id = ? AND rt.deleted_at IS NULL
          AND t.kind = 'SYSTEM' AND t.code IN ('promo','seo_acceptance','risk_acceptance','security_acceptance','ts_group_message','ts_announcement','ts_help_center_doc','ts_special_training','gatepay_l0_no_impact','gatepay_l1_potential_impact','gatepay_l2_needs_change')
    `, requirementID).Scan(&protected).Error
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(tagIDs)+len(protected))
	for _, id := range tagIDs {
		seen[id] = struct{}{}
	}
	for _, id := range protected {
		if _, ok := seen[id]; !ok {
			tagIDs = append(tagIDs, id)
		}
	}
	return tagIDs, nil
}

func (l *TagLogic) resolveNamesToTags(spaceID string, names []string) ([]repo.TagRecord, error) {
	normalized := dedupeNormalizedTagNames(names)
	resolved := make([]repo.TagRecord, 0, len(normalized))
	customCount := 0
	toCreate := make([]string, 0)
	for _, name := range normalized {
		row, findErr := l.svcCtx.TagRepo.FindVisibleByName(l.ctx, spaceID, name)
		if findErr == nil {
			resolved = append(resolved, row)
			if row.Kind == tagKindCustom {
				customCount++
			}
			continue
		}
		if !errors.Is(findErr, repo.ErrTagNotFound) {
			return nil, findErr
		}
		if err := validateTagName(name); err != nil {
			return nil, err
		}
		toCreate = append(toCreate, name)
		customCount++
	}
	if customCount > maxCustomTagsPerItem {
		return nil, ErrRequirementCustomTagLimit
	}

	userID := l.currentUserID()
	for _, name := range toCreate {
		row, createErr := l.svcCtx.TagRepo.Create(l.ctx, repo.CreateTagInput{
			SpaceID:   spaceID,
			Name:      name,
			Kind:      tagKindCustom,
			CreatedBy: userID,
		})
		if createErr != nil {
			if !errors.Is(createErr, repo.ErrTagDuplicate) {
				return nil, createErr
			}
			row, createErr = l.svcCtx.TagRepo.FindVisibleByName(l.ctx, spaceID, name)
			if createErr != nil {
				return nil, createErr
			}
		}
		resolved = append(resolved, row)
	}
	return resolved, nil
}

func dedupeNormalizedTagNames(names []string) []string {
	out := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, raw := range names {
		name := normalizeTagName(raw)
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out
}

func tagsOrEmpty(rows []repo.TagRecord) []types.Tag {
	if len(rows) == 0 {
		return []types.Tag{}
	}
	out := make([]types.Tag, 0, len(rows))
	for _, row := range rows {
		out = append(out, tagToDTO(row))
	}
	return out
}

func (l *LifecycleAPILogic) loadRequirementTags(requirementID string) []types.Tag {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTagRepo == nil {
		return []types.Tag{}
	}
	rows, err := l.svcCtx.RequirementTagRepo.ListByRequirementID(l.ctx, requirementID)
	if err != nil {
		return []types.Tag{}
	}
	return tagsOrEmpty(rows)
}

// syncBusinessLines 标签变更后自动同步协作业务线，失败只打日志不中断主流程。
func (l *TagLogic) syncBusinessLines(requirementID string, oldTagIDs []string, newTagIDs []string) {
	sync := NewTagBusinessSync(l.ctx, l.svcCtx.TagBusinessMappingModel, l.svcCtx.BusinessLinkRepo, l.svcCtx.RequirementsModel, l.svcCtx.DefaultDB)
	if err := sync.SyncBusinessLinesByTags(requirementID, oldTagIDs, newTagIDs); err != nil {
		LogSyncError(requirementID, "sync", err)
	}
}
