package logic

import (
	"context"
	"fmt"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"

	"gorm.io/gorm"
)

// replaceRequirementBusinessLines 把本次旧写已经决定的三个角色镜像到新表。
// 必须用当前事务里的 DB，失败时和旧表一起回滚。
func (l *LifecycleAPILogic) replaceRequirementBusinessLines(requirementID, initiatorID, leadID string, collaborationIDs []string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("requirement business line store is not configured")
	}
	return replaceRequirementBusinessLinesDB(l.ctx, l.svcCtx.DefaultDB, requirementID, initiatorID, leadID, collaborationIDs)
}

func replaceRequirementBusinessLinesDB(ctx context.Context, db *gorm.DB, requirementID, initiatorID, leadID string, collaborationIDs []string) error {
	if err := model.ReplaceRequirementBusinessLines(ctx, db, requirementID, initiatorID, leadID, collaborationIDs); err != nil {
		return fmt.Errorf("write requirement_business_line: %w", err)
	}
	return nil
}

// readsRequirementBusinessFromNewTable 只认 RequirementBusinessReadFromTable=requirement_business_line。
// 缺省或其他值都继续读旧路径，避免配错把线上展示切空。
func (l *LifecycleAPILogic) readsRequirementBusinessFromNewTable() bool {
	return l != nil && l.svcCtx != nil && l.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable()
}

// overlayRequirementBusinessLines 先保留旧读取结果。配置指向新表时，用未删除的角色行替换三条业务线。
func (l *LifecycleAPILogic) overlayRequirementBusinessLines(requirementID, businessID, leadBusinessID string, businessIDs []string) (string, string, []string, error) {
	if !l.readsRequirementBusinessFromNewTable() {
		return businessID, leadBusinessID, businessIDs, nil
	}
	if l.svcCtx.DefaultDB == nil {
		return "", "", nil, fmt.Errorf("requirement business line store is not configured")
	}
	lines, err := model.LoadRequirementBusinessLines(l.ctx, l.svcCtx.DefaultDB, requirementID)
	if err != nil {
		return "", "", nil, err
	}
	if lines.BusinessIDs == nil {
		lines.BusinessIDs = []string{}
	}
	return lines.BusinessID, lines.LeadBusinessID, lines.BusinessIDs, nil
}

// requirementBusinessFieldResolver 查询筛选发生在组装结果之前，配置指向新表时直接改 SQL。
// 其他实体、其他字段、以及旧表配置都保持原解析器。
func (l *SearchQueryLogic) requirementBusinessFieldResolver(entity, key string, resolver queryengine.FieldResolver) queryengine.FieldResolver {
	if l == nil || l.svcCtx == nil || entity != "requirement" || !l.svcCtx.ConfPtr().ReadsRequirementBusinessFromNewTable() {
		return resolver
	}
	hierarchy, ok := resolver.(queryengine.BusinessHierarchyResolver)
	if !ok {
		return resolver
	}
	switch key {
	case "initiator_business":
		// 发起、主导各最多一行，用子查询，避免 JOIN 把需求列表放大。
		hierarchy.BaseResolver = queryengine.DirectColumnResolver{Expression: queryrequirement.RequirementBusinessLineScalar("r", model.RequirementBusinessTypeInitiator)}
	case "lead_business":
		hierarchy.BaseResolver = queryengine.DirectColumnResolver{Expression: queryrequirement.RequirementBusinessLineScalar("r", model.RequirementBusinessTypeLead)}
	case "collaborator_business":
		// 协作可以多行，沿用原来的 JOIN 别名，只把表换成带类型的新表。
		base, _ := hierarchy.BaseResolver.(queryrequirement.RequirementBusinessResolver)
		alias := base.Alias
		if alias == "" {
			alias = "rb"
		}
		hierarchy.BaseResolver = queryrequirement.RequirementBusinessLineResolver{
			Alias:        alias,
			BusinessType: model.RequirementBusinessTypeCollaboration,
		}
	default:
		return resolver
	}
	return hierarchy
}
