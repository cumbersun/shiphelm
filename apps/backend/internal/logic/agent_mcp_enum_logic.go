package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// ListEnums 查询指定实体的当前启用枚举，泛化自旧版 codrive.bug.enums（原先硬编码只查 bug 的 6 个字段）。
// entity_type 是通用的 entity_type+field_key 配置表 key，本身不需要白名单——查不到配置的实体
// 只是返回空 fields，不构成信息泄露（枚举配置本身不是用户数据，不需要对象级可见性校验）。
// 省略 keys 时返回该实体当前全部启用字段（对齐 GET /api/enums 给人用前端的默认行为）。
func (l *AgentMCPLogic) ListEnums(req *types.AgentEnumListRequest) (*types.AgentEnumListResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("enum service is not configured")
	}
	entityType := strings.TrimSpace(req.EntityType)
	if entityType == "" {
		return nil, fmt.Errorf("%w: entity_type is required", ErrAgentValidation)
	}
	keys := make([]string, 0, len(req.Keys))
	for _, key := range req.Keys {
		if trimmed := strings.TrimSpace(key); trimmed != "" {
			keys = append(keys, trimmed)
		}
	}
	// REQ-3774 G-2：tags 不在枚举表里（它按空间维护），单独取一份挂在 Tags 上，
	// 并把它从枚举查询的 keys 里摘掉——否则枚举表查不到它，会返回一个空 field
	// 让调用方以为"这个空间没有标签"。
	wantTags := false
	enumKeys := make([]string, 0, len(keys))
	for _, key := range keys {
		if strings.EqualFold(key, "tags") {
			wantTags = true
			continue
		}
		enumKeys = append(enumKeys, key)
	}
	keys = enumKeys
	var tags []types.AgentTagOption
	var err error
	if wantTags {
		tags, err = l.ListAgentSpaceTags(req.SpaceID)
		if err != nil {
			return nil, err
		}
	}
	itemsByField := make(map[string][]types.AgentEnumItem)
	fieldOrder := make([]string, 0)
	// Feedback validates against the native PRD dictionary, not enum_configs.
	// Expose exactly that same source; do not invent defaults or persist a copy.
	if entityType == "feedback" {
		for _, field := range []struct {
			key    string
			values []string
		}{
			{"attributes.site", feedbackSites}, {"attributes.clientTypes", feedbackClients}, {"attributes.tagIds", feedbackTags},
		} {
			fieldOrder = append(fieldOrder, field.key)
			for _, value := range field.values {
				itemsByField[field.key] = append(itemsByField[field.key], types.AgentEnumItem{ItemKey: value, CnValue: value})
			}
		}
	} else {
		if l.svcCtx.EnumConfigsModel == nil {
			return nil, fmt.Errorf("enum config model is not configured")
		}
		rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, entityType, keys, false)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row == nil {
				continue
			}
			if _, seen := itemsByField[row.FieldKey]; !seen {
				fieldOrder = append(fieldOrder, row.FieldKey)
			}
			itemsByField[row.FieldKey] = append(itemsByField[row.FieldKey], types.AgentEnumItem{
				ItemKey:   row.ItemKey,
				CnValue:   row.CnValue,
				EnValue:   row.EnValue,
				IsDefault: row.IsDefault,
			})
		}
	}
	// 显式传了 keys 时，即使某个 key 查不到任何行也要在响应里占位返回空 items——
	// 让调用方能区分"这个字段没有可选值"和"我打错字段名"。省略 keys 时没有基准列表可占位，
	// 就按查到的字段顺序（field_key 字典序，来自 SQL 的 order by）如实返回。
	if len(keys) > 0 {
		fields := make([]types.AgentEnumField, 0, len(keys))
		for _, fieldKey := range keys {
			items := itemsByField[fieldKey]
			if items == nil {
				items = []types.AgentEnumItem{}
			}
			fields = append(fields, types.AgentEnumField{FieldKey: fieldKey, Items: items})
		}
		return &types.AgentEnumListResponse{Fields: fields, Tags: tags}, nil
	}
	fields := make([]types.AgentEnumField, 0, len(fieldOrder))
	for _, fieldKey := range fieldOrder {
		fields = append(fields, types.AgentEnumField{FieldKey: fieldKey, Items: itemsByField[fieldKey]})
	}
	return &types.AgentEnumListResponse{Fields: fields, Tags: tags}, nil
}
