/**
 * @file internal/logic/query_view_grouping.go
 * @module query-views
 * @description 视图唯一组合分组、关联字段权限与分组明细精确回查。
 * @owner hankin
 */
package logic

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/columnresolver"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
)

type QueryGroupPath struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func isViewPersonGroup(resource queryengine.Resource, key string) bool {
	return slices.ContainsFunc(resource.Fields, func(field *queryengine.Field) bool {
		return field.Key == key && field.DataType == fieldtype.FieldUser
	})
}

func viewGroupSource(resource queryengine.Resource, key string) (queryengine.Resource, *queryengine.Field, error) {
	for _, field := range resource.Fields {
		if field.Key != key {
			continue
		}
		if !field.Capability.Groupable {
			return resource, nil, fmt.Errorf("field %s is not groupable", key)
		}
		if projection, ok := field.Resolver.(queryengine.ViewGroupProjection); ok {
			var source queryengine.Resource
			var err error
			if projection.Entity == "task" {
				source = queryrequirement.TaskGroupingResource()
			} else {
				source, err = getQueryResource(projection.Entity)
			}
			if err != nil {
				return resource, nil, err
			}
			for _, original := range source.Fields {
				if original.Key == projection.Key {
					return source, original, nil
				}
			}
			return resource, nil, fmt.Errorf("关联分组字段 %s 已失效", key)
		}
		return resource, field, nil
	}
	return resource, nil, fmt.Errorf("group field %s not found", key)
}

// Aggregate values in a correlated subquery, so JOIN fan-out never duplicates the outer item.
func (l *SearchQueryLogic) viewGroupExpression(req *QuerySearchRequest, resource queryengine.Resource, key string) (string, []any, error) {
	source, field, err := viewGroupSource(resource, key)
	if err != nil {
		return "", nil, err
	}
	state := newQueryBuildState(source)
	resolved, err := queryengine.ResolveGroupField(field.Resolver, queryengine.ResolveContext{ResourceAlias: source.Alias})
	if err != nil {
		return "", nil, err
	}
	expr := resolved.Expression
	if hierarchy, ok := l.requirementBusinessFieldResolver(source.Entity, field.Key, field.Resolver).(queryengine.BusinessHierarchyResolver); ok {
		expr, resolved.Joins, err = businessHierarchyGroupExpression(hierarchy, queryengine.ResolveContext{ResourceAlias: source.Alias})
		if err != nil {
			return "", nil, err
		}
	}
	state.addJoins(resolved.Joins)
	condition := fmt.Sprintf("%s.id = %s.id", source.Alias, resource.Alias)
	args := []any{}
	if source.Table == resource.Table && source.Entity == resource.Entity {
		// The inner owner alias must differ from the outer alias, including direct SQL resolvers.
		inner := "vg_owner"
		qualifier := regexp.MustCompile(`\b` + regexp.QuoteMeta(source.Alias) + `\.`)
		expr = qualifier.ReplaceAllString(expr, inner+".")
		for i := range state.joins {
			state.joins[i].On = qualifier.ReplaceAllString(state.joins[i].On, inner+".")
			state.joins[i].Table = qualifier.ReplaceAllString(state.joins[i].Table, inner+".")
		}
		condition = fmt.Sprintf("%s.id = %s.id AND %s.deleted_at IS NULL", inner, resource.Alias, inner)
		source.Alias = inner
	} else {
		switch {
		case source.Table == "work_items":
			// Requirement work items inherit their requirement's read permission; independent missions are unrelated.
			condition = fmt.Sprintf("wi.requirement_id = %s.id::text AND wi.deleted_at IS NULL AND wi.work_item_type = 'requirement'", resource.Alias)
		case source.Entity == "bug":
			condition = fmt.Sprintf("b.requirement_id::text = %s.id::text", resource.Alias)
		case source.Entity == "project":
			condition = fmt.Sprintf("p.id = %s.project_id", resource.Alias)
		default:
			return "", nil, fmt.Errorf("unsupported related source")
		}
		if source.Table != "work_items" {
			defaults, scopeArgs, err := l.buildDefaultFilterSQL(&QuerySearchRequest{Entity: source.Entity, SpaceID: req.SpaceID, SpaceIDs: req.SpaceIDs}, source, state)
			if err != nil {
				return "", nil, err
			}
			if defaults != "" {
				condition = "(" + condition + ") AND (" + defaults + ")"
				args = append(args, scopeArgs...)
			}
		}
	}
	joins := ""
	for _, join := range state.joinList() {
		joins += fmt.Sprintf(" %s JOIN %s %s ON %s", join.Type, join.Table, join.Alias, join.On)
	}
	values := fmt.Sprintf("SELECT DISTINCT (%s)::text AS value FROM %s %s%s WHERE %s", expr, source.Table, source.Alias, joins, condition)
	// JSONB distinguishes an empty set from a scalar and avoids delimiter collisions in multi-values.
	sql := fmt.Sprintf("(SELECT COALESCE(jsonb_agg(vg_values.value ORDER BY vg_values.value) FILTER (WHERE vg_values.value IS NOT NULL AND vg_values.value <> ''), '[]'::jsonb)::text FROM (%s) vg_values)", values)
	return sql, args, nil
}

func (l *SearchQueryLogic) viewGroupPathSQL(req *QuerySearchRequest, resource queryengine.Resource, path []QueryGroupPath) (string, []any, error) {
	if len(path) > 3 {
		return "", nil, fmt.Errorf("分组路径最多 3 级")
	}
	clauses := []string{}
	args := []any{}
	seen := map[string]bool{}
	for _, segment := range path {
		if seen[segment.Key] {
			return "", nil, fmt.Errorf("duplicate group path")
		}
		seen[segment.Key] = true
		expr, exprArgs, err := l.viewGroupExpression(req, resource, segment.Key)
		if err != nil {
			return "", nil, err
		}
		values, err := viewGroupValues(segment.Value)
		if err != nil {
			return "", nil, err
		}
		sort.Strings(values)
		encoded, _ := json.Marshal(values)
		operator := " = "
		if len(values) == 1 && isViewPersonGroup(resource, segment.Key) {
			operator = " @> "
		}
		clauses = append(clauses, expr+"::jsonb"+operator+"?::jsonb")
		args = append(args, exprArgs...)
		args = append(args, string(encoded))
	}
	return strings.Join(clauses, " AND "), args, nil
}

func viewGroupValues(value any) ([]string, error) {
	if value == nil {
		return []string{}, nil
	}
	switch v := value.(type) {
	case []any:
		result := []string{}
		seen := map[string]bool{}
		for _, part := range v {
			text, ok := part.(string)
			if !ok {
				return nil, fmt.Errorf("组合分组值必须是字符串数组")
			}
			if !seen[text] {
				result = append(result, text)
				seen[text] = true
			}
		}
		return result, nil
	case []string:
		return append([]string{}, v...), nil
	default:
		return nil, fmt.Errorf("组合分组值必须是数组")
	}
}

func (l *SearchQueryLogic) finishViewGroups(resource queryengine.Resource, keys []string, nodes []QueryGroupNode) ([]QueryGroupNode, map[string]map[string]string, error) {
	dicts := map[string]map[string]string{}
	var walk func([]QueryGroupNode, int) ([]QueryGroupNode, error)
	walk = func(level []QueryGroupNode, depth int) ([]QueryGroupNode, error) {
		if len(level) == 0 || depth >= len(keys) {
			return level, nil
		}
		key := keys[depth]
		source, field, err := viewGroupSource(resource, key)
		if err != nil {
			return nil, err
		}
		flat := []QueryGroupNode{}
		items := []map[string]interface{}{}
		for i := range level {
			values, err := viewGroupValues(level[i].Value)
			if err != nil {
				return nil, err
			}
			for _, value := range values {
				flat = append(flat, QueryGroupNode{Value: value})
				if field.ColumnDisplay != nil {
					if item := syntheticItemForColumnJsonPath(field.ColumnDisplay.JsonPath, value); item != nil {
						items = append(items, item)
					}
				}
			}
		}
		labels, ranks, err := l.buildGroupSortLabels(source.Entity, field.Key, classifyGroupSortKind(field), flat)
		if err != nil {
			return nil, err
		}
		if field.ColumnDisplay != nil {
			copyField := *field
			copyField.Capability.Columnable = true
			resolved, err := queryengine.BuildColumnDicts(l.ctx, source.Entity, items, []*queryengine.Field{&copyField}, columnresolver.NewGroupRegistry(l.svcCtx.DefaultDB), []string{field.Key})
			if err != nil {
				return nil, err
			}
			for value, label := range resolved[field.ColumnDisplay.DictKey] {
				labels[value] = label
			}
		}
		if source.Entity == "requirement" && field.Key == "current_visible_node" {
			for _, option := range enums.RequirementStatusOptions {
				labels[option.Value] = option.DisplayName
			}
		}
		if dicts[key] == nil {
			dicts[key] = map[string]string{}
		}
		for value, label := range labels {
			dicts[key][value] = label
		}
		sortKeys := map[string][]groupSortKey{}
		for i := range level {
			values, _ := viewGroupValues(level[i].Value)
			sort.SliceStable(values, func(a, b int) bool {
				return lessGroupSortKey(buildGroupSortKey(values[a], classifyGroupSortKind(field), ranks, labels), buildGroupSortKey(values[b], classifyGroupSortKind(field), ranks, labels))
			})
			level[i].Value = values
			id := groupValueMapKey(values)
			for _, value := range values {
				sortKeys[id] = append(sortKeys[id], buildGroupSortKey(value, classifyGroupSortKind(field), ranks, labels))
			}
			children, err := walk(level[i].Children, depth+1)
			if err != nil {
				return nil, err
			}
			level[i].Children = children
		}
		sort.SliceStable(level, func(a, b int) bool {
			left, right := sortKeys[groupValueMapKey(level[a].Value)], sortKeys[groupValueMapKey(level[b].Value)]
			if len(left) == 0 || len(right) == 0 {
				return len(left) > len(right)
			}
			for i := 0; i < len(left) && i < len(right); i++ {
				if lessGroupSortKey(left[i], right[i]) {
					return true
				}
				if lessGroupSortKey(right[i], left[i]) {
					return false
				}
			}
			return len(left) < len(right)
		})
		return level, nil
	}
	result, err := walk(nodes, 0)
	return result, dicts, err
}
