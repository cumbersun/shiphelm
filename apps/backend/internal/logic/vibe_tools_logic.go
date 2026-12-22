package logic

import (
	"context"
	"fmt"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/apps/backend/internal/vibecatalog"

	"github.com/zeromicro/go-zero/core/logx"
)

type VibeToolsLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

type vibeToolRow struct {
	ID            string `gorm:"column:id"`
	SkillKey      string `gorm:"column:skill_key"`
	Name          string `gorm:"column:name"`
	DisplayName   string `gorm:"column:display_name"`
	Status        string `gorm:"column:status"`
	ToolType      string `gorm:"column:tool_type"`
	FunctionGroup string `gorm:"column:function_group"`
	StageLabel    string `gorm:"column:stage_label"`
	Extra         string `gorm:"column:extra"`
}

func NewVibeToolsLogic(ctx context.Context, svcCtx *svc.ServiceContext) *VibeToolsLogic {
	return &VibeToolsLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

func (l *VibeToolsLogic) List() (*types.VibeToolListData, error) {
	items, err := l.loadItems()
	if err != nil {
		return nil, err
	}
	resp := &types.VibeToolListData{List: make([]types.VibeToolItem, 0, len(items))}
	for _, item := range items {
		resp.List = append(resp.List, toVibeToolItem(item))
	}
	return resp, nil
}

func (l *VibeToolsLogic) Landscape() (*types.VibeToolLandscapeData, error) {
	items, err := l.loadItems()
	if err != nil {
		return nil, err
	}
	landscape := vibecatalog.BuildLandscape(items)
	return &types.VibeToolLandscapeData{
		Summary: types.VibeToolLandscapeSummary{
			Total:                landscape.Summary.Total,
			AgentSkillRuleCount:  landscape.Summary.AgentSkillRuleCount,
			ToolPlatformMcpCount: landscape.Summary.ToolPlatformMcpCount,
		},
		GroupsByFunction: toVibeToolGroups(landscape.GroupsByFunction),
		GroupsByStage:    toVibeToolGroups(landscape.GroupsByStage),
		GroupsByType:     toVibeToolGroups(landscape.GroupsByType),
	}, nil
}

func (l *VibeToolsLogic) loadItems() ([]vibecatalog.Item, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database is not configured")
	}

	var rows []vibeToolRow
	query := `
select
    id,
    skill_key,
    name,
    coalesce(display_name, '') as display_name,
    status,
    coalesce(tool_type, '') as tool_type,
    coalesce(function_group, '') as function_group,
    coalesce(stage_label, '') as stage_label,
    extra::text as extra
from public.skills
where deleted_at is null
order by created_at asc, name asc
`
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(query).Scan(&rows).Error; err != nil {
		return nil, err
	}

	source := make([]vibecatalog.Row, 0, len(rows))
	for _, row := range rows {
		source = append(source, vibecatalog.Row{
			ID:            row.ID,
			SkillKey:      row.SkillKey,
			Name:          row.Name,
			DisplayName:   row.DisplayName,
			Status:        row.Status,
			ToolType:      row.ToolType,
			FunctionGroup: row.FunctionGroup,
			StageLabel:    row.StageLabel,
			Extra:         row.Extra,
		})
	}
	return vibecatalog.BuildItems(source)
}

func toVibeToolItem(item vibecatalog.Item) types.VibeToolItem {
	return types.VibeToolItem{
		ID:                item.ID,
		SkillKey:          item.SkillKey,
		Name:              item.Name,
		DisplayName:       item.DisplayName,
		ToolType:          item.ToolType,
		FunctionGroup:     item.FunctionGroup,
		StageLabel:        item.StageLabel,
		Owner:             item.Owner,
		Business:          item.Business,
		ProjectExamples:   item.ProjectExamples,
		OneLineCapability: item.OneLineCapability,
		Advantages:        item.Advantages,
		Disadvantages:     item.Disadvantages,
		Status:            item.Status,
	}
}

func toVibeToolGroups(groups []vibecatalog.Group) []types.VibeToolGroup {
	resp := make([]types.VibeToolGroup, 0, len(groups))
	for _, group := range groups {
		items := make([]types.VibeToolItem, 0, len(group.Items))
		for _, item := range group.Items {
			items = append(items, toVibeToolItem(item))
		}
		resp = append(resp, types.VibeToolGroup{
			Key:         group.Key,
			Label:       group.Label,
			Description: group.Description,
			Count:       group.Count,
			Items:       items,
		})
	}
	return resp
}
