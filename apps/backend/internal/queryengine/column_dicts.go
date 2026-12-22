package queryengine

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

type resolveGroup struct {
	Type     DictResolverType
	FieldKey string
	DictKey  string
	Values   []string
}

// BuildColumnDicts 按字段 ColumnDisplay 从本页 items 抽原始值，经 DictResolver 生成 search.dicts。
// resolvers：Type → 实现；visibleKeys 为空表示处理全部可列字段。
func BuildColumnDicts(
	ctx context.Context,
	entity string,
	items []map[string]interface{},
	fields []*Field,
	resolvers map[DictResolverType]DictResolver,
	visibleKeys []string,
) (map[string]map[string]string, error) {
	groups := collectResolveGroups(items, fields, visibleKeys)
	if len(groups) == 0 {
		return map[string]map[string]string{}, nil
	}
	return buildDicts(ctx, entity, groups, resolvers)
}

func collectResolveGroups(items []map[string]interface{}, fields []*Field, visibleKeys []string) map[string]resolveGroup {
	visible := map[string]struct{}{}
	for _, k := range visibleKeys {
		k = strings.TrimSpace(k)
		if k != "" {
			visible[k] = struct{}{}
		}
	}

	groups := map[string]resolveGroup{}
	seen := map[string]map[string]struct{}{}

	for _, f := range fields {
		if f == nil {
			continue
		}
		cd := f.ColumnDisplay
		if !f.Capability.Columnable || cd == nil || cd.Resolver == nil || strings.TrimSpace(cd.DictKey) == "" {
			continue
		}
		if len(visible) > 0 {
			if _, ok := visible[f.Key]; !ok {
				continue
			}
		}

		dictKey := strings.TrimSpace(cd.DictKey)
		enumKey := strings.TrimSpace(cd.Resolver.FieldKey)
		if enumKey == "" {
			enumKey = f.Key
		}
		if seen[dictKey] == nil {
			seen[dictKey] = map[string]struct{}{}
			groups[dictKey] = resolveGroup{
				Type:     cd.Resolver.Type,
				FieldKey: enumKey,
				DictKey:  dictKey,
			}
		}

		for _, item := range items {
			for _, raw := range jsonPathStrings(item, cd.JsonPath) {
				if raw == "" {
					continue
				}
				if _, ok := seen[dictKey][raw]; ok {
					continue
				}
				seen[dictKey][raw] = struct{}{}
				g := groups[dictKey]
				g.Values = append(g.Values, raw)
				groups[dictKey] = g
			}
		}
	}
	return groups
}

func buildDicts(
	ctx context.Context,
	entity string,
	groups map[string]resolveGroup,
	resolvers map[DictResolverType]DictResolver,
) (map[string]map[string]string, error) {
	result := make(map[string]map[string]string, len(groups))
	for dictKey, g := range groups {
		r, ok := resolvers[g.Type]
		if !ok || r == nil {
			return nil, fmt.Errorf("unknown column dict resolver type: %s", g.Type)
		}
		dict, err := r.Resolve(ctx, g.Values, ResolveArgs{Entity: entity, FieldKey: g.FieldKey})
		if err != nil {
			return nil, err
		}
		if dict == nil {
			dict = map[string]string{}
		}
		result[dictKey] = dict
	}
	return result, nil
}

var pathPartPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)(?:\[([^\]]+)\])?$`)

// jsonPathStrings 从 item 按简易 jsonPath 取值。
// 支持：$.a / $.a.b / $.arr[*].x / $.members[roleKey=PD].users[*].userId
// 支持字段等值筛选与多值：roleKey=PMO|PM、businessType=LEAD、memberType=OWNER。
func jsonPathStrings(item map[string]interface{}, path string) []string {
	path = strings.TrimSpace(path)
	if path == "" || item == nil {
		return nil
	}
	path = strings.TrimPrefix(path, "$.")
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return nil
	}

	nodes := []any{item}
	for _, rawPart := range strings.Split(path, ".") {
		rawPart = strings.TrimSpace(rawPart)
		if rawPart == "" {
			return nil
		}
		nodes = applyPathPart(nodes, rawPart)
		if len(nodes) == 0 {
			return nil
		}
	}

	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, flattenPathValues(n)...)
	}
	return out
}

func applyPathPart(nodes []any, part string) []any {
	m := pathPartPattern.FindStringSubmatch(part)
	if m == nil {
		return nil
	}
	key, filter := m[1], m[2]
	next := make([]any, 0, len(nodes))
	for _, node := range nodes {
		obj, ok := node.(map[string]interface{})
		if !ok || obj == nil {
			continue
		}
		child, ok := obj[key]
		if !ok || child == nil {
			continue
		}
		if filter == "" {
			next = append(next, child)
			continue
		}
		next = append(next, filterCollection(child, filter)...)
	}
	return next
}

func filterCollection(v any, filter string) []any {
	arr, ok := asInterfaceSlice(v)
	if !ok {
		return nil
	}
	filter = strings.TrimSpace(filter)
	if filter == "*" {
		return arr
	}
	filterKey, filterValues, hasEquality := strings.Cut(filter, "=")
	if hasEquality && filterKey != "" {
		allowed := map[string]struct{}{}
		for _, one := range strings.Split(filterValues, "|") {
			one = strings.TrimSpace(one)
			if one != "" {
				allowed[strings.ToUpper(one)] = struct{}{}
			}
		}
		out := make([]any, 0, len(arr))
		for _, el := range arr {
			obj, ok := el.(map[string]interface{})
			if !ok {
				continue
			}
			value, _ := obj[filterKey].(string)
			if _, ok := allowed[strings.ToUpper(strings.TrimSpace(value))]; ok {
				out = append(out, el)
			}
		}
		return out
	}
	return nil
}

func asInterfaceSlice(v any) ([]any, bool) {
	arr, ok := v.([]any)
	return arr, ok
}

func flattenPathValues(v any) []string {
	if v == nil {
		return nil
	}
	switch t := v.(type) {
	case string:
		s := strings.TrimSpace(t)
		if s == "" {
			return nil
		}
		return []string{s}
	case []string:
		out := make([]string, 0, len(t))
		for _, s := range t {
			s = strings.TrimSpace(s)
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	case []interface{}:
		out := make([]string, 0, len(t))
		for _, one := range t {
			out = append(out, flattenPathValues(one)...)
		}
		return out
	case float64:
		return []string{strings.TrimSpace(fmt.Sprintf("%.0f", t))}
	case int64:
		return []string{fmt.Sprintf("%d", t)}
	case int:
		return []string{fmt.Sprintf("%d", t)}
	default:
		s := strings.TrimSpace(fmt.Sprintf("%v", t))
		if s == "" || s == "<nil>" {
			return nil
		}
		return []string{s}
	}
}
