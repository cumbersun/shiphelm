package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/gorm"
)

// TagBusinessSync 负责标签关联/解关联时自动维护协作业务线。
type TagBusinessSync struct {
	ctx               context.Context
	tagMappingModel   model.TagBusinessMappingModel
	businessLinkRepo  repo.BusinessLinkRepository
	requirementsModel model.RequirementsModel
	lineDB            *gorm.DB
}

func NewTagBusinessSync(ctx context.Context, tagMappingModel model.TagBusinessMappingModel, businessLinkRepo repo.BusinessLinkRepository, requirementsModel model.RequirementsModel, lineDB *gorm.DB) *TagBusinessSync {
	return &TagBusinessSync{
		ctx:               ctx,
		tagMappingModel:   tagMappingModel,
		businessLinkRepo:  businessLinkRepo,
		requirementsModel: requirementsModel,
		lineDB:            lineDB,
	}
}

// SyncBusinessLinesByTags 标签变更后，按差集增量更新协作业务线。
// 新增标签映射的业务线追加，移除标签映射的业务线删减，其余存量保留。
// 与主导业务线冲突时跳过，不报错。
func (s *TagBusinessSync) SyncBusinessLinesByTags(requirementID string, oldTagIDs []string, newTagIDs []string) error {
	if s == nil || s.tagMappingModel == nil || s.businessLinkRepo == nil {
		return nil
	}

	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}

	// 1. 查新旧标签映射
	oldBizIDs, err := s.tagMappingModel.GetBusinessIDsByTagIDs(s.ctx, oldTagIDs)
	if err != nil {
		return err
	}
	newBizIDs, err := s.tagMappingModel.GetBusinessIDsByTagIDs(s.ctx, newTagIDs)
	if err != nil {
		return err
	}

	// 2. 计算差集：要追加的（新有旧无）和要移除的（旧有新无）
	added, removed := diffBusinessLines(oldBizIDs, newBizIDs)
	if len(added) == 0 && len(removed) == 0 {
		return nil
	}

	// 3. 获取需求的主导业务线
	leadBusinessID, err := s.getLeadBusinessID(requirementID)
	if err != nil {
		return err
	}

	// 4. 过滤主导业务线
	added = filterBusinessIDs(added, leadBusinessID)

	// 5. 获取现有协作业务线，做增量更新
	existingBizIDs, err := s.businessLinkRepo.GetRequirementBusinessIDs(s.ctx, requirementID)
	if err != nil {
		return err
	}

	// 先移除，再追加
	final := removeBusinessIDs(existingBizIDs, removed)
	final = mergeUnique(final, added)

	return s.replaceCollaborations(requirementID, final)
}

// RefreshBusinessLinesByTags 按当前所有标签映射全量刷新协作业务线。
// 用于没有旧标签信息的场景（如协同确认后触发），只保留当前标签映射的业务线。
func (s *TagBusinessSync) RefreshBusinessLinesByTags(requirementID string, tagIDs []string) error {
	if s == nil || s.tagMappingModel == nil || s.businessLinkRepo == nil {
		return nil
	}
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" {
		return nil
	}

	mappedBizIDs, err := s.tagMappingModel.GetBusinessIDsByTagIDs(s.ctx, tagIDs)
	if err != nil {
		return err
	}

	leadBusinessID, err := s.getLeadBusinessID(requirementID)
	if err != nil {
		return err
	}

	filteredBizIDs := filterBusinessIDs(mappedBizIDs, leadBusinessID)
	return s.replaceCollaborations(requirementID, filteredBizIDs)
}

// UnsyncBusinessLinesByTags 解关联标签后，移除映射表中对应的协作业务线。
// 只删除映射来源的业务线，保留用户手动添加的。
func (s *TagBusinessSync) UnsyncBusinessLinesByTags(requirementID string, tagID string) error {
	if s == nil || s.tagMappingModel == nil || s.businessLinkRepo == nil {
		return nil
	}

	requirementID = strings.TrimSpace(requirementID)
	tagID = strings.TrimSpace(tagID)
	if requirementID == "" || tagID == "" {
		return nil
	}

	// 1. 查映射表获取要删除的 business_id
	mappedBizIDs, err := s.tagMappingModel.GetBusinessIDsByTagIDs(s.ctx, []string{tagID})
	if err != nil {
		return err
	}
	if len(mappedBizIDs) == 0 {
		return nil
	}

	// 2. 获取现有协作业务线
	existingBizIDs, err := s.businessLinkRepo.GetRequirementBusinessIDs(s.ctx, requirementID)
	if err != nil {
		return err
	}

	// 3. 移除映射表中对应的业务线
	remaining := removeBusinessIDs(existingBizIDs, mappedBizIDs)

	return s.replaceCollaborations(requirementID, remaining)
}

// replaceCollaborations 先替换旧协作表。有新表连接时，在同一事务里按当前发起、主导和这次协作重写新表。
func (s *TagBusinessSync) replaceCollaborations(requirementID string, collaborationIDs []string) error {
	if s.lineDB == nil {
		return s.businessLinkRepo.ReplaceRequirementBusinesses(s.ctx, requirementID, collaborationIDs)
	}
	initiatorID, leadID, err := s.getRequirementBusinessRoles(requirementID)
	if err != nil {
		return err
	}
	return s.lineDB.WithContext(s.ctx).Transaction(func(tx *gorm.DB) error {
		if err := repo.NewBusinessLinkRepository(tx).ReplaceRequirementBusinesses(s.ctx, requirementID, collaborationIDs); err != nil {
			return err
		}
		return replaceRequirementBusinessLinesDB(s.ctx, tx, requirementID, initiatorID, leadID, collaborationIDs)
	})
}

func (s *TagBusinessSync) getLeadBusinessID(requirementID string) (string, error) {
	_, leadID, err := s.getRequirementBusinessRoles(requirementID)
	return leadID, err
}

func (s *TagBusinessSync) getRequirementBusinessRoles(requirementID string) (initiatorID, leadID string, err error) {
	if s.requirementsModel == nil {
		return "", "", nil
	}
	req, err := s.requirementsModel.FindOne(s.ctx, requirementID)
	if err != nil {
		if err == sqlx.ErrNotFound {
			return "", "", nil
		}
		return "", "", err
	}
	if req == nil {
		return "", "", nil
	}
	if req.BusinessId.Valid {
		initiatorID = strings.TrimSpace(req.BusinessId.String)
	}
	if req.LeadBusinessId.Valid {
		leadID = strings.TrimSpace(req.LeadBusinessId.String)
	}
	return initiatorID, leadID, nil
}

// filterBusinessIDs 从列表中移除与主导业务线冲突的项。
func filterBusinessIDs(bizIDs []string, leadBusinessID string) []string {
	leadBusinessID = strings.TrimSpace(leadBusinessID)
	if leadBusinessID == "" {
		return bizIDs
	}
	filtered := make([]string, 0, len(bizIDs))
	for _, id := range bizIDs {
		if strings.TrimSpace(id) != leadBusinessID {
			filtered = append(filtered, id)
		}
	}
	return filtered
}

// diffBusinessLines 计算新旧业务线列表的差集。
// 返回 added（新有旧无）和 removed（旧有新无）。
func diffBusinessLines(oldIDs, newIDs []string) (added, removed []string) {
	oldSet := make(map[string]struct{}, len(oldIDs))
	for _, id := range oldIDs {
		oldSet[strings.TrimSpace(id)] = struct{}{}
	}
	newSet := make(map[string]struct{}, len(newIDs))
	for _, id := range newIDs {
		newSet[strings.TrimSpace(id)] = struct{}{}
	}

	for _, id := range newIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := oldSet[id]; !ok {
			added = append(added, id)
		}
	}
	for _, id := range oldIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := newSet[id]; !ok {
			removed = append(removed, id)
		}
	}
	return
}

// mergeUnique 合并两个列表并去重。
func mergeUnique(existing, added []string) []string {
	seen := make(map[string]struct{}, len(existing)+len(added))
	out := make([]string, 0, len(existing)+len(added))
	for _, id := range existing {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	for _, id := range added {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out
}

// removeBusinessIDs 从列表中移除指定的业务线。
func removeBusinessIDs(existing, toRemove []string) []string {
	removeSet := make(map[string]struct{}, len(toRemove))
	for _, id := range toRemove {
		removeSet[strings.TrimSpace(id)] = struct{}{}
	}
	remaining := make([]string, 0, len(existing))
	for _, id := range existing {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := removeSet[id]; !ok {
			remaining = append(remaining, id)
		}
	}
	return remaining
}

// LogSyncError 记录同步错误，不中断主流程。
func LogSyncError(requirementID string, action string, err error) {
	if err == nil {
		return
	}
	logx.WithContext(context.Background()).Errorf("[tag-business-sync] %s failed requirement_id=%s: %v", action, requirementID, err)
}
