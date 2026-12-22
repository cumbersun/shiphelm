package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type AuditLogLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewAuditLogLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AuditLogLogic {
	return &AuditLogLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// ListAuditLogs 查询审计日志列表
func (l *AuditLogLogic) ListAuditLogs(resourceType, resourceID, actionType string, page, pageSize int) ([]types.AuditLogItem, int64, error) {
	// 传了 resourceId 但没传 resourceType 时，默认为 requirement
	if resourceType == "" && resourceID != "" {
		resourceType = "REQUIREMENT"
	}

	// 统一 resourceType 为大写（数据库存储为大写）
	resourceType = strings.ToUpper(resourceType)

	// 权限校验：只有管理员或资源相关人可以查看审计日志
	if resourceType == "FEEDBACK" {
		if _, err := readAuthorizedFeedback(l.ctx, l.svcCtx, resourceID); err != nil {
			return nil, 0, err
		}
	} else if !IsAdminFromCtx(l.ctx) {
		userID, err := GetUserIDFromCtx(l.ctx)
		if err != nil {
			return nil, 0, err
		}
		// 非管理员必须指定具体资源 ID
		if resourceID == "" {
			return nil, 0, ErrPermAuditLogAdmin
		}
		// 根据资源类型校验权限
		switch resourceType {
		case "REQUIREMENT":
			isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, resourceID, userID)
			if err != nil {
				return nil, 0, err
			}
			if !isRelated {
				hasBizAccess, err := HasRequirementBusinessAccess(l.ctx, l.svcCtx, resourceID)
				if err != nil || !hasBizAccess {
					return nil, 0, ErrPermAuditLogView
				}
			}
		case "PROJECT":
			// PROJECT 资源权限规则：
			// 1) 先遍历该项目下所有 requirement，只要对任意 requirement 满足 IsRequirementRelatedParty 即视为有权限；
			// 2) 若 requirement 维度均不命中，再回退检查 project_members（是项目成员即可）；
			// 3) 两者都不满足则无权限。
			hasProjectAccess, err := l.hasProjectAuditLogAccess(resourceID, userID)
			if err != nil {
				return nil, 0, err
			}
			if !hasProjectAccess {
				return nil, 0, ErrPermAuditLogView
			}
		case "BUG":
			// 审计日志为只读历史记录，用户能访问 bug 页面即已有访问权限，不再重复校验
		default:
			return nil, 0, ErrPermAuditLogAdmin
		}
	}

	filter := model.AuditLogsFilter{
		ResourceType: resourceType,
		ResourceID:   resourceID,
		ActionType:   actionType,
	}

	total, err := l.svcCtx.AuditLogsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * pageSize
	logs, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, filter, offset, pageSize)
	if err != nil {
		return nil, 0, err
	}

	// 批量查询用户名
	actorIdNameMap, actorIdAvatarMap := l.batchResolveActorNames(logs)

	items := make([]types.AuditLogItem, 0, len(logs))
	for _, log := range logs {
		log = feedbackAuditForDisplay(log)
		item := types.AuditLogItem{
			ID:           log.Id,
			ResourceType: log.ResourceType,
			ActionType:   log.ActionType,
			CreatedAt:    log.CreatedAt.Unix(),
		}

		if log.ResourceId.Valid {
			s := log.ResourceId.String
			item.ResourceID = &s
		}
		if log.ActorId.Valid {
			item.ActorID = log.ActorId.String
			if !log.ActorName.Valid {
				if name, ok := actorIdNameMap[log.ActorId.String]; ok {
					item.ActorName = name
				}
			}
			if avatar, ok := actorIdAvatarMap[log.ActorId.String]; ok {
				item.ActorAvatarURL = avatar
			}
		}
		if log.ActorName.Valid {
			item.ActorName = log.ActorName.String
		}

		// 解析 context JSON
		if log.Context != "" && log.Context != "{}" {
			_ = json.Unmarshal([]byte(log.Context), &item.Context)
		}

		// 解析 prev_state JSON
		if log.PrevState != "" && log.PrevState != "{}" {
			_ = json.Unmarshal([]byte(log.PrevState), &item.PrevState)
		}

		// 生成 displayFields
		item.DisplayFields = l.buildDisplayFields(log)

		items = append(items, item)
	}

	return items, total, nil
}

// hasProjectAuditLogAccess 判断用户是否有 PROJECT 审计日志访问权限。
// 规则：
// 1) 命中任意一个项目内 requirement 的相关方权限即放行；
// 2) 否则再检查是否为项目成员。
func (l *AuditLogLogic) hasProjectAuditLogAccess(projectID, userID string) (bool, error) {
	projectID = strings.TrimSpace(projectID)
	userID = strings.TrimSpace(userID)
	if projectID == "" || userID == "" {
		return false, nil
	}
	if l == nil || l.svcCtx == nil {
		return false, fmt.Errorf("service context not available")
	}

	// 分页扫描项目下 requirements，避免一次性加载过多数据。
	if l.svcCtx.RequirementsModel != nil {
		const pageSize = 200
		offset := 0
		for {
			requirements, err := l.svcCtx.RequirementsModel.FindList(l.ctx, model.RequirementsFilter{
				ProjectID: projectID,
			}, offset, pageSize)
			if err != nil {
				return false, err
			}
			if len(requirements) == 0 {
				break
			}
			for _, requirement := range requirements {
				if requirement == nil || strings.TrimSpace(requirement.Id) == "" {
					continue
				}
				isRelated, err := IsRequirementRelatedParty(l.ctx, l.svcCtx, requirement.Id, userID)
				if err != nil {
					return false, err
				}
				if isRelated {
					return true, nil
				}
			}
			if len(requirements) < pageSize {
				break
			}
			offset += pageSize
		}
	}

	// requirement 维度未命中时，回退检查项目成员权限。
	return IsProjectMember(l.ctx, l.svcCtx, projectID, userID)
}

// batchResolveActorNames 批量根据 actor_id 查询用户名和头像
func (l *AuditLogLogic) batchResolveActorNames(logs []*model.AuditLogs) (nameMap map[string]string, avatarMap map[string]string) {
	actorIdSet := make(map[string]struct{})
	for _, log := range logs {
		if log.ActorId.Valid && !log.ActorName.Valid {
			actorIdSet[log.ActorId.String] = struct{}{}
		}
	}

	if len(actorIdSet) == 0 {
		return map[string]string{}, map[string]string{}
	}

	actorIds := make([]string, 0, len(actorIdSet))
	for id := range actorIdSet {
		actorIds = append(actorIds, id)
	}

	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, actorIds)
	if err != nil {
		return map[string]string{}, map[string]string{}
	}

	nameMap = make(map[string]string, len(users))
	avatarMap = make(map[string]string, len(users))
	for _, user := range users {
		nameMap[user.Id] = user.Username
		if user.AvatarURL.Valid {
			avatarMap[user.Id] = strings.TrimSpace(user.AvatarURL.String)
		}
	}

	return nameMap, avatarMap
}

// buildDisplayFields 根据 audit_rules 配置生成展示字段
func (l *AuditLogLogic) buildDisplayFields(log *model.AuditLogs) []types.AuditDisplayField {
	var fields []types.AuditDisplayField

	// 查找匹配的审计规则
	rules, err := l.svcCtx.AuditRulesModel.FindAllEnabled(l.ctx)
	if err != nil {
		return fields
	}

	var matchedRule *model.AuditRules
	for _, rule := range rules {
		if rule.ResourceType == log.ResourceType && rule.ActionType == log.ActionType {
			matchedRule = rule
			break
		}
	}

	if matchedRule == nil || matchedRule.DisplayFields == "" {
		displayLen := 0
		if matchedRule != nil {
			displayLen = len(matchedRule.DisplayFields)
		}
		fmt.Printf("[audit][buildDisplayFields] no matching rule or empty display_fields, resourceType=%s actionType=%s, ruleFound=%v displayFieldsLen=%d\n",
			log.ResourceType, log.ActionType, matchedRule != nil, displayLen)
		return fields
	}

	// 解析 display_fields 配置
	var displayFieldsConfig []auditDisplayFieldConfig
	if err := json.Unmarshal([]byte(matchedRule.DisplayFields), &displayFieldsConfig); err != nil {
		fmt.Printf("[audit][buildDisplayFields] unmarshal error: %v, displayFields=%s\n", err, matchedRule.DisplayFields[:min(200, len(matchedRule.DisplayFields))])
		return fields
	}
	fmt.Printf("[audit][buildDisplayFields] matched rule, fieldCount=%d, context=%s\n", len(displayFieldsConfig), log.Context[:min(200, len(log.Context))])

	// 解析 context
	var ctx map[string]interface{}
	_ = json.Unmarshal([]byte(log.Context), &ctx)

	for _, cfg := range displayFieldsConfig {
		value := ctx[cfg.Key]

		// 空值过滤：未传入或为空的字段不展示
		if isEmptyValue(value) {
			fmt.Printf("[audit][buildDisplayFields] skip empty field: %s\n", cfg.Key)
			continue
		}

		// JSONCleared 表示字段被显式清空，展示为"已清空"
		if value == model.JSONCleared {
			value = "已清空"
		}

		// 如果配置了 lookup，查数据库转换 ID 为名称
		if cfg.Lookup != nil && value != nil {
			value = l.lookupDisplayValue(cfg.Lookup, value)
		}

		if cfg.TagMapping != nil {
			// tag_mapping 用于将存储值（如状态码/枚举值）映射为可读展示文案。
			// 兼容单值与数组值（例如多选标签场景），未命中映射时保持原值返回。
			value = applyTagMapping(value, cfg.TagMapping)
		}

		fmt.Printf("[audit][buildDisplayFields] add field: %s (%s) = %v\n", cfg.Key, cfg.Label, value)
		fields = append(fields, types.AuditDisplayField{
			Key:        cfg.Key,
			Label:      cfg.Label,
			Value:      value,
			Type:       cfg.Type,
			IsRichText: cfg.IsRichText,
		})
	}
	fmt.Printf("[audit][buildDisplayFields] total fields: %d\n", len(fields))

	return fields
}

// lookupDisplayValue 根据 lookup 配置将 ID 转换为名称
func (l *AuditLogLogic) lookupDisplayValue(lookup *auditDisplayLookup, value interface{}) interface{} {
	if lookup == nil || value == nil {
		return value
	}

	if lookup.IsArray {
		ids, ok := value.([]interface{})
		if !ok {
			return value
		}
		names := make([]string, 0, len(ids))
		for _, id := range ids {
			idStr := fmt.Sprintf("%v", id)
			name := l.lookupSingleName(lookup, idStr)
			names = append(names, name)
		}
		return names
	}

	idStr := fmt.Sprintf("%v", value)
	return l.lookupSingleName(lookup, idStr)
}

// lookupSingleName 查库获取单条记录名称
func (l *AuditLogLogic) lookupSingleName(lookup *auditDisplayLookup, idStr string) string {
	query := fmt.Sprintf("SELECT %s FROM %s WHERE %s = $1 LIMIT 1",
		lookup.NameField, lookup.Table, lookup.IDField)

	var name sql.NullString
	if err := l.svcCtx.DefaultDB.Raw(query, idStr).Scan(&name).Error; err != nil {
		return idStr // 查不到或出错时返回原始值
	}
	if name.Valid {
		return name.String
	}
	return idStr
}

type auditDisplayFieldConfig struct {
	Key        string              `json:"key"`
	Label      string              `json:"label"`
	Type       string              `json:"type"`
	Lookup     *auditDisplayLookup `json:"lookup,omitempty"`
	TagMapping map[string]string   `json:"tag_mapping,omitempty"`
	MaxLength  int                 `json:"max_length,omitempty"`
	IsRichText bool                `json:"is_rich_text,omitempty"`
}

// applyTagMapping 将配置化的 tag_mapping 应用到字段值上。
// 数据库存储格式：{"major": "主要 P2"}，即 map[string]string。
func applyTagMapping(value interface{}, mapping map[string]string) interface{} {
	if value == nil || len(mapping) == 0 {
		return value
	}

	switch v := value.(type) {
	case []interface{}:
		// 数组场景逐项映射，保持数组结构，便于前端按"、"拼接展示。
		mapped := make([]interface{}, 0, len(v))
		for _, item := range v {
			mapped = append(mapped, mapSingleTagValue(item, mapping))
		}
		return mapped
	default:
		return mapSingleTagValue(value, mapping)
	}
}

func mapSingleTagValue(value interface{}, mapping map[string]string) interface{} {
	key := strings.TrimSpace(fmt.Sprintf("%v", value))
	if key == "" {
		return value
	}

	label, ok := mapping[key]
	if !ok || strings.TrimSpace(label) == "" {
		return value
	}
	return label
}

type auditDisplayLookup struct {
	Table         string `json:"table"`
	IDField       string `json:"id_field"`
	NameField     string `json:"name_field"`
	IDSourceField string `json:"id_source_field"`
	IsArray       bool   `json:"is_array"`
}

func nullStringToString(ns interface{}) string {
	if ns == nil {
		return ""
	}
	switch v := ns.(type) {
	case string:
		return v
	default:
		return ""
	}
}

func timeToUnix(t time.Time) int64 {
	return t.Unix()
}

// isEmptyValue 判断值是否为空（nil、空字符串、空数组、空对象）
// 注意：model.JSONCleared 表示字段被显式清空（JSON null 或 ""），不算空值
func isEmptyValue(v interface{}) bool {
	if v == nil {
		return true
	}
	if v == model.JSONCleared {
		return false
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val) == ""
	case []interface{}:
		return len(val) == 0
	case map[string]interface{}:
		return len(val) == 0
	default:
		return false
	}
}
