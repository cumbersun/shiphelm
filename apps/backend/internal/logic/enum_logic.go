package logic

import (
	"context"
	"slices"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// PRD V3.2 §2.5: available even when feedback dictionaries have not been seeded.
var feedbackSuggestionTypeOptions = []types.EnumItemData{
	{Key: "functional_optimization", CnValue: "功能优化", EnValue: "Functional optimization", IsActive: true},
	{Key: "interaction_optimization", CnValue: "交互优化", EnValue: "Interaction optimization", IsActive: true},
	{Key: "copy_optimization", CnValue: "文案优化", EnValue: "Copy optimization", IsActive: true},
	{Key: "new_feature", CnValue: "新增功能", EnValue: "New feature", IsActive: true},
	{Key: "configuration_change", CnValue: "配置修改", EnValue: "Configuration change", IsActive: true},
}

// EnumLogic 枚举配置业务逻辑
type EnumLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewEnumLogic(ctx context.Context, svcCtx *svc.ServiceContext) *EnumLogic {
	return &EnumLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// List 查询枚举配置，按 field_key 分组返回。
// showAll=true 时额外返回 active=false 的项（用于历史数据展示）。
func (l *EnumLogic) List(entityType string, keys []string, showAll bool) (*types.EnumsResp, error) {
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, entityType, keys, showAll)
	if err != nil {
		return nil, err
	}

	// 按 field_key 分组
	grouped := make(map[string][]types.EnumItemData)
	for _, row := range rows {
		grouped[row.FieldKey] = append(grouped[row.FieldKey], types.EnumItemData{
			Key:      row.ItemKey,
			CnValue:  row.CnValue,
			EnValue:  row.EnValue,
			IsActive: row.Active,
		})
	}
	if entityType == "feedback" && (len(keys) == 0 || slices.Contains(keys, "suggestion_type")) && len(grouped["suggestion_type"]) == 0 {
		grouped["suggestion_type"] = slices.Clone(feedbackSuggestionTypeOptions)
	}

	// 如果传了 keys 但某些 key 没有数据，也要返回空数组
	for _, k := range keys {
		if _, ok := grouped[k]; !ok {
			grouped[k] = []types.EnumItemData{}
		}
	}

	return &types.EnumsResp{
		Code:    0,
		Message: "success",
		Data:    grouped,
	}, nil
}
