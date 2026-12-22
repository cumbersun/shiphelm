/**
 * @file internal/logic/query_groups_logic.go
 * @module query-views
 * @description 统一查询的三级分组树与组合模式入口。
 * @owner totoro-wbe
 */
package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/columnresolver"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// 与 queryengine.jsonPathStrings 的 path part 规则一致，用于合成伪 item。
var groupDictPathPartPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\[([^\]]+)\])?$`)

// QueryGroupBy 分组字段。
type QueryGroupBy struct {
	Key string `json:"key"`
}

// QueryGroupsRequest POST /api/query/groups 入参。
type QueryGroupsRequest struct {
	GroupMode     string          `json:"groupMode,omitempty"`
	Entity        string          `json:"entity"`
	Filter        QueryFilterNode `json:"filter"`
	GroupBy       []QueryGroupBy  `json:"groupBy"`
	SpaceID       string          `json:"spaceId,omitempty"`
	SpaceIDs      []string        `json:"spaceIds,omitempty"`
	RequirementID string          `json:"requirementId,omitempty"`
}

// QueryGroupNode 分组树节点（结构 + count，不含实体行）。
type QueryGroupNode struct {
	Key      string           `json:"key"`
	Value    any              `json:"value"`
	Count    int64            `json:"count"`
	Children []QueryGroupNode `json:"children,omitempty"`
}

// QueryGroupsResponse POST /api/query/groups 出参。
type QueryGroupsResponse struct {
	Groups []QueryGroupNode             `json:"groups"`
	Dicts  map[string]map[string]string `json:"dicts"`
}

const queryGroupCountAlias = "__qe_count"

// Groups 按 groupBy 返回分组树（最多 3 层）。
//
// 流水线（与产品文档 §5 / §3.3 / §9.1 对齐）：
//  1. 校验 groupBy 长度与 groupable；
//  2. filter / 默认条件 / 权限与 Search 同源（禁止另写 WHERE）；
//  3. SQL：GROUP BY + COUNT(DISTINCT id) 产出扁平聚合行；
//  4. 内存拼树（按人归组时使用 SQL 去重的父组计数）；
//  5. 内存按字段规则重排同层组头（枚举定义序 / 人员展示名 / 业务线名称；null 沉底；不按 count）；
//  6. 用与 Search 相同的 BuildColumnDicts 生成 dicts（仅 groupBy 字段），供前端解析组头文案；
//  7. 返回 groups + dicts（不含实体行、不做 cursor）。
func (l *SearchQueryLogic) Groups(req *QueryGroupsRequest) (*QueryGroupsResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("request is required")
	}
	if err := l.ensureQueryEntitySpaceAccess(&QuerySearchRequest{
		Entity:        req.Entity,
		SpaceID:       req.SpaceID,
		SpaceIDs:      req.SpaceIDs,
		RequirementID: req.RequirementID,
	}); err != nil {
		return nil, err
	}
	n := len(req.GroupBy)
	if n < 1 || n > 3 {
		return nil, fmt.Errorf("分组字段数量须为 1 至 3")
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	resource, err := getQueryResource(req.Entity)
	if err != nil {
		return nil, err
	}

	// ----- 与 Search 同源的条件构建（§9.1）-----
	// 转成 QuerySearchRequest，复用 validate / buildFilterSQL / buildDefaultFilterSQL /
	// expandAssigneeGroupFilter，保证「组上 count」与「同 filter 下 search.total」同一隐藏条件。
	searchReq := &QuerySearchRequest{
		Entity:        req.Entity,
		Filter:        req.Filter,
		SpaceID:       req.SpaceID,
		SpaceIDs:      req.SpaceIDs,
		RequirementID: req.RequirementID,
	}
	state := newQueryBuildState(resource)
	state.request = searchReq

	if err := l.validateRequestKeys(searchReq, state); err != nil {
		return nil, err
	}
	if err := l.validateGroupByKeys(req.GroupBy, state); err != nil {
		return nil, err
	}

	if req.Entity == "schedule" {
		if err := l.expandAssigneeGroupFilter(&searchReq.Filter, searchReq.SpaceID); err != nil {
			return nil, err
		}
	}

	whereSQL, whereArgs, err := l.buildFilterSQL(&searchReq.Filter, state)
	if err != nil {
		return nil, err
	}
	defaultWhereSQL, defaultWhereArgs, err := l.buildDefaultFilterSQL(searchReq, resource, state)
	if err != nil {
		return nil, err
	}
	whereSQL, whereArgs = mergeWhereClause(whereSQL, whereArgs, defaultWhereSQL, defaultWhereArgs)

	// ----- 解析 groupBy 表达式并收集 JOIN -----
	// 业务线层级字段不能直接用 Resolve().Expression：那是按 name 的排序表达式；
	// 组头 value 必须是 UUID（父优先），前端才能用 key+value 回灌 /query/search filter。
	groupKeys := make([]string, 0, n)
	groupExprs := make([]string, 0, n)
	selectParts := make([]string, 0, n+1)
	selectArgs := []any{}
	var personJoins []clause.Expr
	var groupSubtotals bool
	resolveCtx := queryengine.ResolveContext{ResourceAlias: resource.Alias}
	for _, g := range req.GroupBy {
		key := strings.TrimSpace(g.Key)
		field, ok := state.fieldMap[key]
		if !ok || field == nil {
			return nil, fmt.Errorf("groupBy.key %s not found", key)
		}
		var expr string
		if req.GroupMode == "combination" {
			expression, args, err := l.viewGroupExpression(searchReq, resource, key)
			if err != nil {
				return nil, err
			}
			if isViewPersonGroup(resource, key) {
				alias := fmt.Sprintf("vg_person_%d", len(groupKeys))
				personJoins = append(personJoins, clause.Expr{
					SQL:  "LEFT JOIN LATERAL jsonb_array_elements_text(" + expression + "::jsonb) AS " + alias + "(id) ON true",
					Vars: args,
				})
				// 保留数组响应格式，人员为空的工作项仍归入空组。
				expression = fmt.Sprintf("CASE WHEN %[1]s.id IS NULL THEN '[]' ELSE jsonb_build_array(%[1]s.id)::text END", alias)
				args = nil
				groupSubtotals = groupSubtotals || len(groupKeys) > 0
			}
			groupKeys = append(groupKeys, key)
			groupExprs = append(groupExprs, strconv.Itoa(len(groupKeys)))
			selectParts = append(selectParts, fmt.Sprintf("%s AS %s", expression, key))
			selectArgs = append(selectArgs, args...)
			continue
		}
		// 分组与筛选共用同一套读取路径，否则组头计数和列表筛选会对不上。
		if hierarchyResolver, ok := l.requirementBusinessFieldResolver(resource.Entity, key, field.Resolver).(queryengine.BusinessHierarchyResolver); ok {
			groupExpr, joins, err := businessHierarchyGroupExpression(hierarchyResolver, resolveCtx)
			if err != nil {
				return nil, err
			}
			state.addJoins(joins)
			expr = groupExpr
		} else {
			resolved, err := queryengine.ResolveGroupField(field.Resolver, resolveCtx)
			if err != nil {
				return nil, err
			}
			state.addJoins(resolved.Joins)
			expr = resolved.Expression
		}
		groupKeys = append(groupKeys, key)
		groupExprs = append(groupExprs, expr)
		selectParts = append(selectParts, fmt.Sprintf("%s AS %s", expr, key))
	}
	// 用 DISTINCT 主表 id 计数，避免一对多 JOIN 放大行数导致 count 虚高。
	selectParts = append(selectParts, fmt.Sprintf("COUNT(DISTINCT %s.id) AS %s", resource.Alias, queryGroupCountAlias))

	db := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(fmt.Sprintf("%s %s", resource.Table, resource.Alias))
	for _, join := range state.joinList() {
		db = db.Joins(fmt.Sprintf("%s JOIN %s %s ON %s", join.Type, join.Table, join.Alias, join.On))
	}
	for _, join := range personJoins {
		db = db.Joins(join.SQL, join.Vars...)
	}
	if whereSQL != "" {
		db = db.Where(whereSQL, whereArgs...)
	}
	// SQL 阶段只做聚合；同层组头的产品顺序在下方内存排序中确定（勿依赖此处 ORDER BY）。
	db = db.Select(strings.Join(selectParts, ", "), selectArgs...)
	if req.GroupMode == "combination" {
		columns := []clause.Column{}
		if groupSubtotals {
			// 一个工作项可命中同级多个成员组，父组必须按自己的路径统计去重数。
			prefixes := make([]string, 0, n)
			for depth := 1; depth <= n; depth++ {
				prefixes = append(prefixes, "("+strings.Join(groupExprs[:depth], ", ")+")")
			}
			columns = append(columns, clause.Column{Name: "GROUPING SETS (" + strings.Join(prefixes, ", ") + ")", Raw: true})
		} else {
			for _, expression := range groupExprs {
				columns = append(columns, clause.Column{Name: expression, Raw: true})
			}
		}
		db = db.Clauses(clause.GroupBy{Columns: columns})
	} else {
		db = db.Group(strings.Join(groupExprs, ", "))
	}

	dryRun := db.Session(&gorm.Session{DryRun: true}).Find(&[]map[string]interface{}{})
	listSQL := dryRun.Statement.SQL.String()
	listVars := dryRun.Statement.Vars
	l.Infof("query/groups sql=%s vars=%v executableSql=%s", listSQL, listVars, renderExecutableSQL(listSQL, listVars))

	rows := make([]map[string]interface{}, 0)
	if err := db.Scan(&rows).Error; err != nil {
		return nil, err
	}

	// ----- 拼树：扁平 (k0,k1,count) → 嵌套 groups -----
	if req.GroupMode == "combination" {
		for _, row := range rows {
			for _, key := range groupKeys {
				raw := normalizeGroupValue(row[key])
				var values []string
				if text, ok := raw.(string); ok && json.Unmarshal([]byte(text), &values) == nil {
					row[key] = values
				}
			}
		}
		tree := buildGroupsTreeWithSubtotals(groupKeys, rows, groupSubtotals)
		sorted, dicts, err := l.finishViewGroups(resource, groupKeys, tree)
		if err != nil {
			return nil, err
		}
		return &QueryGroupsResponse{Groups: sorted, Dicts: dicts}, nil
	}

	// ----- 过滤无权限空间的分组节点 -----
	tree := filterGroupNodesByAuthorizedSpaces(l.ctx, groupKeys, buildGroupsTree(groupKeys, rows))

	// ----- 内存排序（§3.3）：枚举定义序 / 人员展示名 / 业务线名称；null 沉底；不按 count -----
	// 前端按响应顺序渲染，无需再排。
	sorted, err := l.applyGroupNodeSort(req.Entity, state, groupKeys, tree)
	if err != nil {
		return nil, err
	}

	// ----- dicts：与 Search 同一套 ColumnDisplay + DictResolver（迭代组头额外带日期区间） -----
	// 组头只有 key/value，没有实体 DTO；先按字段 JsonPath 合成伪 item，再走 BuildColumnDicts。
	// visibleKeys 限定为 groupBy 字段，避免扫全量列定义。
	dictItems := buildGroupDictItems(state, groupKeys, sorted)
	dicts, err := queryengine.BuildColumnDicts(
		l.ctx,
		resource.Entity,
		dictItems,
		resource.Fields,
		columnresolver.NewGroupRegistry(l.svcCtx.DefaultDB),
		groupKeys,
	)
	if err != nil {
		return nil, err
	}
	if dicts == nil {
		dicts = map[string]map[string]string{}
	}

	return &QueryGroupsResponse{
		Groups: sorted,
		Dicts:  dicts,
	}, nil
}

// buildGroupDictItems 把分组树中的 value 转成 BuildColumnDicts 可消费的伪 items。
// 每个非空组头 value 生成一条 item，结构满足该字段 ColumnDisplay.JsonPath
// （如 $.priority、$.leadBusinessId、$.members[roleKey=PD].users[*].userId）。
func buildGroupDictItems(state *queryBuildState, groupKeys []string, nodes []QueryGroupNode) []map[string]interface{} {
	if state == nil || len(groupKeys) == 0 || len(nodes) == 0 {
		return nil
	}
	valuesByKey := collectGroupValuesByKey(nodes)
	items := make([]map[string]interface{}, 0)
	for _, key := range groupKeys {
		field := state.fieldMap[key]
		if field == nil || field.ColumnDisplay == nil {
			continue
		}
		path := strings.TrimSpace(field.ColumnDisplay.JsonPath)
		if path == "" {
			continue
		}
		for _, raw := range valuesByKey[key] {
			if item := syntheticItemForColumnJsonPath(path, raw); item != nil {
				items = append(items, item)
			}
		}
	}
	return items
}

// collectGroupValuesByKey 遍历整棵树，按节点 key 收集非空 value（去重）。
func collectGroupValuesByKey(nodes []QueryGroupNode) map[string][]any {
	seen := map[string]map[string]struct{}{}
	out := map[string][]any{}
	var walk func([]QueryGroupNode)
	walk = func(list []QueryGroupNode) {
		for _, n := range list {
			if n.Value != nil {
				id := groupValueString(n.Value)
				if id != "" {
					if seen[n.Key] == nil {
						seen[n.Key] = map[string]struct{}{}
					}
					if _, ok := seen[n.Key][id]; !ok {
						seen[n.Key][id] = struct{}{}
						out[n.Key] = append(out[n.Key], n.Value)
					}
				}
			}
			if len(n.Children) > 0 {
				walk(n.Children)
			}
		}
	}
	walk(nodes)
	return out
}

// syntheticItemForColumnJsonPath 按 ColumnDisplay.JsonPath 自叶向根拼出伪 item，
// 使 queryengine.jsonPathStrings 能抽出与 Search 实体行相同的原始 id。
func syntheticItemForColumnJsonPath(jsonPath string, value any) map[string]interface{} {
	path := strings.TrimSpace(jsonPath)
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" || value == nil {
		return nil
	}

	var node any = value
	parts := strings.Split(path, ".")
	for i := len(parts) - 1; i >= 0; i-- {
		rawPart := strings.TrimSpace(parts[i])
		if rawPart == "" {
			return nil
		}
		m := groupDictPathPartPattern.FindStringSubmatch(rawPart)
		if m == nil {
			return nil
		}
		key, filter := m[1], m[2]
		switch {
		case filter == "":
			node = map[string]interface{}{key: node}
		case filter == "*":
			node = map[string]interface{}{key: []any{node}}
		case strings.HasPrefix(filter, "roleKey="):
			role := ""
			for _, one := range strings.Split(strings.TrimPrefix(filter, "roleKey="), "|") {
				one = strings.TrimSpace(one)
				if one != "" {
					role = one
					break
				}
			}
			if role == "" {
				return nil
			}
			obj, ok := node.(map[string]interface{})
			if !ok || obj == nil {
				obj = map[string]interface{}{}
			}
			obj["roleKey"] = role
			node = map[string]interface{}{key: []any{obj}}
		default:
			return nil
		}
	}
	item, ok := node.(map[string]interface{})
	if !ok {
		return nil
	}
	return item
}

func (l *SearchQueryLogic) validateGroupByKeys(groupBy []QueryGroupBy, state *queryBuildState) error {
	for _, g := range groupBy {
		key := strings.TrimSpace(g.Key)
		if key == "" {
			return fmt.Errorf("groupBy.key is required")
		}
		field, ok := state.fieldMap[key]
		if !ok {
			return fmt.Errorf("groupBy.key %s not found", key)
		}
		if !field.Capability.Groupable {
			return fmt.Errorf("[%s]暂不支持分组,请去掉后重试", field.Label)
		}
	}
	return nil
}

// buildGroupsTree 将 SQL 聚合行拼成 groups 树。
// 按每级 value 归并并递归构建最多三级树，父计数为叶子计数之和。
// 注意：本函数不负责产品排序，顺序由 applyGroupNodeSort 决定。
func buildGroupsTree(groupKeys []string, rows []map[string]interface{}) []QueryGroupNode {
	return buildGroupsTreeWithSubtotals(groupKeys, rows, false)
}

func buildGroupsTreeWithSubtotals(groupKeys []string, rows []map[string]interface{}, hasSubtotals bool) []QueryGroupNode {
	if len(groupKeys) == 0 {
		return []QueryGroupNode{}
	}
	key := groupKeys[0]
	order := []string{}
	buckets := map[string][]map[string]interface{}{}
	values := map[string]any{}
	for _, row := range rows {
		value := normalizeGroupValue(lookupRowValue(row, key))
		id := groupValueMapKey(value)
		if _, exists := buckets[id]; !exists {
			order = append(order, id)
			values[id] = value
		}
		buckets[id] = append(buckets[id], row)
	}
	result := []QueryGroupNode{}
	for _, id := range order {
		node := QueryGroupNode{Key: key, Value: values[id]}
		childRows := buckets[id]
		if hasSubtotals && len(groupKeys) > 1 {
			childRows = make([]map[string]interface{}, 0, len(buckets[id])-1)
			for _, row := range buckets[id] {
				// 组合分组的空值为 []，只有 GROUPING SETS 的小计行在下一级为 NULL。
				if lookupRowValue(row, groupKeys[1]) == nil {
					node.Count = toInt64(lookupRowValue(row, queryGroupCountAlias))
				} else {
					childRows = append(childRows, row)
				}
			}
		} else {
			for _, row := range buckets[id] {
				node.Count += toInt64(lookupRowValue(row, queryGroupCountAlias))
			}
		}
		if len(groupKeys) > 1 {
			node.Children = buildGroupsTreeWithSubtotals(groupKeys[1:], childRows, hasSubtotals)
		}
		result = append(result, node)
	}
	return result
}

func lookupRowValue(row map[string]interface{}, key string) any {
	if row == nil {
		return nil
	}
	if v, ok := row[key]; ok {
		return v
	}
	// PostgreSQL 未加引号别名会折叠为小写。
	if v, ok := row[strings.ToLower(key)]; ok {
		return v
	}
	return nil
}

func normalizeGroupValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case []byte:
		if len(val) == 0 {
			return nil
		}
		return string(val)
	default:
		return v
	}
}

func groupValueMapKey(v any) string {
	if v == nil {
		return "\x00"
	}
	switch v.(type) {
	case []string, []any:
		encoded, _ := json.Marshal(v)
		return "array:" + string(encoded)
	}
	return fmt.Sprintf("%T:%v", v, v)
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case nil:
		return 0
	case int64:
		return n
	case int:
		return int64(n)
	case int32:
		return int64(n)
	case uint64:
		return int64(n)
	case float64:
		return int64(n)
	case float32:
		return int64(n)
	default:
		return 0
	}
}

// filterGroupNodesByAuthorizedSpaces 过滤 groupBy 中 space_id 字段超出用户授权范围的值。
// 仅当 ListScope 已注入且 SpaceIDs 非空时才过滤，避免误杀。
func filterGroupNodesByAuthorizedSpaces(ctx context.Context, groupKeys []string, nodes []QueryGroupNode) []QueryGroupNode {
	spaceIdx := -1
	for i, key := range groupKeys {
		if key == "space_id" {
			spaceIdx = i
			break
		}
	}
	if spaceIdx < 0 {
		return nodes
	}

	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope || len(scope.SpaceIDs) == 0 {
		return nodes
	}

	authorized := make(map[string]struct{}, len(scope.SpaceIDs))
	for _, id := range scope.SpaceIDs {
		authorized[id] = struct{}{}
	}

	return filterSpaceNodes(spaceIdx, nodes, authorized)
}

func filterSpaceNodes(spaceIdx int, nodes []QueryGroupNode, authorized map[string]struct{}) []QueryGroupNode {
	if len(nodes) == 0 {
		return nodes
	}
	out := make([]QueryGroupNode, 0, len(nodes))
	for _, node := range nodes {
		if !isSpaceNodeAuthorized(node, spaceIdx, authorized) {
			continue
		}
		if len(node.Children) > 0 {
			node.Children = filterSpaceNodes(spaceIdx, node.Children, authorized)
		}
		out = append(out, node)
	}
	return out
}

func isSpaceNodeAuthorized(node QueryGroupNode, spaceIdx int, authorized map[string]struct{}) bool {
	if spaceIdx == 0 {
		return isSpaceValueAuthorized(node.Value, authorized)
	}
	// spaceIdx == 1：当前节点是第一层 groupBy，检查其 children 的 value
	if len(node.Children) == 0 {
		return true
	}
	for _, child := range node.Children {
		if isSpaceValueAuthorized(child.Value, authorized) {
			return true
		}
	}
	return false
}

func isSpaceValueAuthorized(value any, authorized map[string]struct{}) bool {
	if value == nil {
		return true
	}
	spaceID := groupValueString(value)
	if spaceID == "" {
		return true
	}
	_, ok := authorized[spaceID]
	return ok
}
