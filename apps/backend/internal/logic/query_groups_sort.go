/**
 * @file internal/logic/query_groups_sort.go
 * @module query-views
 * @description 逐级分组枚举与人员等稳定排序。
 * @owner hankin
 */
package logic

import (
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/columnresolver"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
)

// groupSortKind 组头内存排序策略（产品 §3.3）。
// SQL 只负责 GROUP BY + count；最终同层顺序在本文件内排定后返回。
type groupSortKind int

const (
	// groupSortByEnum：静态枚举定义序（如 P0→P1→P2→P3）。
	groupSortByEnum groupSortKind = iota
	// groupSortByUser：人员展示名，再比 userId。
	groupSortByUser
	// groupSortByBusiness：业务线名称。
	groupSortByBusiness
	// groupSortByProject：项目名称。
	groupSortByProject
	// groupSortByRequirement：需求标题。
	groupSortByRequirement
	// groupSortByValue：未单独约定时的稳定 value 序兜底。
	groupSortByValue
)

// groupSortKey 同层比较键。null 永远沉底；不按 count。
type groupSortKey struct {
	isNull bool
	// rank：枚举用定义下标；其它类型固定 0，靠 label/id 区分。
	rank int
	// label：人员展示名 / 业务线名称 / 未知枚举的 value / 兜底 value。
	label string
	// id：稳定 tie-break（通常是原始 value 字符串）。
	id string
}

func classifyGroupSortKind(field *queryengine.Field) groupSortKind {
	if field == nil {
		return groupSortByValue
	}
	if field.DataType == fieldtype.FieldUser {
		return groupSortByUser
	}
	// 主导/发起等业务线：Resolver 为 BusinessHierarchyResolver（DataType 仍可能是 enum）。
	if _, ok := field.Resolver.(queryengine.BusinessHierarchyResolver); ok {
		return groupSortByBusiness
	}
	if field.ColumnDisplay != nil && field.ColumnDisplay.Resolver != nil {
		switch field.ColumnDisplay.Resolver.Type {
		case queryengine.DictResolverTypeBusinessLine:
			return groupSortByBusiness
		case queryengine.DictResolverTypeProject:
			return groupSortByProject
		case queryengine.DictResolverTypeRequirement:
			return groupSortByRequirement
		}
	}
	if field.DataType == fieldtype.FieldEnum {
		return groupSortByEnum
	}
	return groupSortByValue
}

// applyGroupNodeSort 按 §3.3 在内存中重排整棵 groups 树。
// - 两层时：先排每个父节点下的 children，再排根层。
// - 每一层使用该层 groupBy 字段自己的规则；不按 count。
func (l *SearchQueryLogic) applyGroupNodeSort(
	entity string,
	state *queryBuildState,
	groupKeys []string,
	nodes []QueryGroupNode,
) ([]QueryGroupNode, error) {
	if len(nodes) == 0 || len(groupKeys) == 0 {
		return nodes, nil
	}

	if len(groupKeys) > 1 {
		for i := range nodes {
			children, err := l.applyGroupNodeSort(entity, state, groupKeys[1:], nodes[i].Children)
			if err != nil {
				return nil, err
			}
			nodes[i].Children = children
		}
	}

	// 第一层（根组头）。
	parentField := state.fieldMap[groupKeys[0]]
	return l.sortGroupNodes(entity, parentField, nodes)
}

// sortGroupNodes 对同一层节点按字段类型规则排序（稳定排序）。
func (l *SearchQueryLogic) sortGroupNodes(
	entity string,
	field *queryengine.Field,
	nodes []QueryGroupNode,
) ([]QueryGroupNode, error) {
	if len(nodes) <= 1 {
		return nodes, nil
	}

	kind := classifyGroupSortKind(field)
	fieldKey := ""
	if field != nil {
		fieldKey = field.Key
	}

	// 批量解析展示标签，避免逐节点查库。
	labelByID, enumRank, err := l.buildGroupSortLabels(entity, fieldKey, kind, nodes)
	if err != nil {
		return nil, err
	}

	keys := make([]groupSortKey, len(nodes))
	for i, n := range nodes {
		keys[i] = buildGroupSortKey(n.Value, kind, enumRank, labelByID)
	}

	indexes := make([]int, len(nodes))
	for i := range indexes {
		indexes[i] = i
	}
	sort.SliceStable(indexes, func(i, j int) bool {
		return lessGroupSortKey(keys[indexes[i]], keys[indexes[j]])
	})

	out := make([]QueryGroupNode, len(nodes))
	for i, idx := range indexes {
		out[i] = nodes[idx]
	}
	return out, nil
}

func (l *SearchQueryLogic) buildGroupSortLabels(
	entity, fieldKey string,
	kind groupSortKind,
	nodes []QueryGroupNode,
) (labelByID map[string]string, enumRank map[string]int, err error) {
	labelByID = map[string]string{}
	enumRank = map[string]int{}

	ids := collectNonNullGroupValueIDs(nodes)
	if len(ids) == 0 {
		return labelByID, enumRank, nil
	}

	switch kind {
	case groupSortByEnum:
		// 定义序：options 声明下标越小越靠前；未登记 value 不进 rank，比较时落到「定义后 + value 序」。
		if opts, ok := enums.GetStaticFieldOptions(entity, fieldKey); ok {
			for i, opt := range opts {
				enumRank[opt.Value] = i
			}
		}
	case groupSortByUser:
		users, err := l.batchGetUsers(ids)
		if err != nil {
			return nil, nil, fmt.Errorf("groups sort load users: %w", err)
		}
		for id, u := range users {
			name := strings.TrimSpace(u.username)
			if name == "" {
				name = strings.TrimSpace(u.userKey)
			}
			labelByID[id] = name
		}
	case groupSortByBusiness:
		resolver := &columnresolver.BusinessLineResolver{DB: l.svcCtx.DefaultDB}
		names, err := resolver.Resolve(l.ctx, ids, queryengine.ResolveArgs{})
		if err != nil {
			return nil, nil, fmt.Errorf("groups sort load businesses: %w", err)
		}
		for id, name := range names {
			labelByID[id] = strings.TrimSpace(name)
		}
	case groupSortByProject:
		resolver := &columnresolver.ProjectResolver{DB: l.svcCtx.DefaultDB}
		names, err := resolver.Resolve(l.ctx, ids, queryengine.ResolveArgs{})
		if err != nil {
			return nil, nil, fmt.Errorf("groups sort load projects: %w", err)
		}
		for id, name := range names {
			labelByID[id] = strings.TrimSpace(name)
		}
	case groupSortByRequirement:
		resolver := &columnresolver.RequirementResolver{DB: l.svcCtx.DefaultDB}
		titles, err := resolver.Resolve(l.ctx, ids, queryengine.ResolveArgs{})
		if err != nil {
			return nil, nil, fmt.Errorf("groups sort load requirements: %w", err)
		}
		for id, title := range titles {
			labelByID[id] = strings.TrimSpace(title)
		}
	}
	return labelByID, enumRank, nil
}

func collectNonNullGroupValueIDs(nodes []QueryGroupNode) []string {
	seen := make(map[string]struct{}, len(nodes))
	ids := make([]string, 0, len(nodes))
	for _, n := range nodes {
		if n.Value == nil {
			continue
		}
		id := groupValueString(n.Value)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids
}

func buildGroupSortKey(
	value any,
	kind groupSortKind,
	enumRank map[string]int,
	labelByID map[string]string,
) groupSortKey {
	if value == nil {
		return groupSortKey{isNull: true}
	}
	id := groupValueString(value)
	key := groupSortKey{id: id}

	switch kind {
	case groupSortByEnum:
		if rank, ok := enumRank[id]; ok {
			key.rank = rank
			key.label = id
		} else {
			// 未出现在定义中的值：排在所有已定义值之后，再按 value 字典序。
			key.rank = len(enumRank)
			if len(enumRank) == 0 {
				// 无静态定义（如动态 options 字段）：整层退化为 value 序。
				key.rank = 0
			}
			key.label = id
		}
	case groupSortByUser, groupSortByBusiness, groupSortByProject, groupSortByRequirement:
		label := strings.TrimSpace(labelByID[id])
		if label == "" {
			// 无展示名：退回按 id（userId / businessId / projectId / requirementId）。
			label = id
		}
		key.label = label
	default:
		key.label = id
	}
	return key
}

func lessGroupSortKey(a, b groupSortKey) bool {
	// null 沉底
	if a.isNull != b.isNull {
		return !a.isNull
	}
	if a.isNull {
		return false
	}
	if a.rank != b.rank {
		return a.rank < b.rank
	}
	if a.label != b.label {
		return a.label < b.label
	}
	return a.id < b.id
}

func groupValueString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case []byte:
		return strings.TrimSpace(string(val))
	default:
		s := strings.TrimSpace(fmt.Sprintf("%v", val))
		if s == "<nil>" {
			return ""
		}
		return s
	}
}
