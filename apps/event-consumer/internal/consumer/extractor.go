package consumer

import (
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
)

// ExtractResourceID extracts the resource ID from a request event using extractor config.
func ExtractResourceID(evt model.RequestEvent, route *topology.RouteConfig, res *topology.ResourceConfig) (string, error) {
	return ExtractResourceIDWithDB(nil, evt, route, res)
}

// ExtractResourceIDWithDB also supports composite business-key resolution for
// routes whose public identifier is not the table primary key.
func ExtractResourceIDWithDB(db *gorm.DB, evt model.RequestEvent, route *topology.RouteConfig, res *topology.ResourceConfig) (string, error) {
	ids, err := ExtractResourceIDsWithDB(db, evt, route, res)
	if err != nil {
		return "", err
	}
	return ids[0], nil
}

// ExtractResourceIDsWithDB 与 ExtractResourceIDWithDB 用同一套规则，区别只在于允许
// 一条规则命中一组 id。
//
// 批量写接口（一次带 N 条建 N 个对象）此前挂空：抽取器只认一个 aggregateId，
// 于是整批对象一条事件都发不出来、进不了 Nexus。而"一条请求发多条事件"本来就是
// 这套机制的常态——建一个需求会顺带发出它全部节点与工作项的 created，只是那条路
// 走的是 children 级联，需要一个父对象挂靠，批量建单没有父对象可挂。
//
// 写法：在响应 JSONPath 里放一个 [*]，例如 $.data.result.created[*].id。
// 不含 [*] 的规则行为与拆分前逐字一致，永远返回恰好一个 id。
func ExtractResourceIDsWithDB(db *gorm.DB, evt model.RequestEvent, route *topology.RouteConfig, res *topology.ResourceConfig) ([]string, error) {
	rules := res.ExtractorRules()
	for _, rule := range rules {
		switch rule.From {
		case "event":
			switch rule.Param {
			case "requestId":
				if val := strings.TrimSpace(evt.RequestID); val != "" {
					return []string{val}, nil
				}
			case "traceId":
				if val := strings.TrimSpace(evt.TraceID); val != "" {
					return []string{val}, nil
				}
			}
		case "path":
			if val := extractPathParam(route.Pattern, evt.Path, rule.Param); val != "" {
				return []string{val}, nil
			}
		case "response":
			if vals, err := extractAllFromJSON(evt.ResponseBody, rule.Path); err == nil && len(vals) > 0 {
				return vals, nil
			}
		case "request":
			if vals, err := extractAllFromJSON(evt.RequestBody, rule.Path); err == nil && len(vals) > 0 {
				return vals, nil
			}
		case "database":
			if db == nil {
				continue
			}
			query := db.Table(res.Table)
			matched := true
			for _, item := range rule.Match {
				value := extractPathParam(route.Pattern, evt.Path, item.PathParam)
				if value == "" {
					matched = false
					break
				}
				query = query.Where(item.Column+" = ?", value)
			}
			if !matched {
				continue
			}
			selectColumn := rule.Select
			if selectColumn == "" {
				selectColumn = "id"
			}
			var value string
			if err := query.Select(selectColumn).Limit(1).Scan(&value).Error; err == nil && value != "" {
				return []string{value}, nil
			}
		}
	}
	return nil, fmt.Errorf("could not extract resource_id from %s %s", evt.Method, evt.Path)
}

// extractPathParam extracts a named path parameter using the matched route pattern.
func extractPathParam(pattern, path, paramName string) string {
	patternParts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	if len(patternParts) != 2 {
		return ""
	}
	templateSegments := strings.Split(strings.Trim(patternParts[1], "/"), "/")
	pathSegments := strings.Split(strings.Trim(path, "/"), "/")
	if len(templateSegments) != len(pathSegments) {
		return ""
	}
	needle := "{" + paramName + "}"
	for i, segment := range templateSegments {
		if segment == needle {
			return pathSegments[i]
		}
	}
	return ""
}

// extractFromJSON extracts a value from JSON using a simple JSONPath (e.g., "$.id").
func extractFromJSON(jsonStr, jsonPath string) (string, error) {
	if jsonStr == "" {
		return "", fmt.Errorf("empty json")
	}

	var data map[string]any
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return "", err
	}
	value, err := walkJSONPath(data, jsonPath)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%v", value), nil
}

// extractAllFromJSON 支持在路径中间放一个 [*] 取出一组值，例如
// $.data.result.created[*].id；不含 [*] 时退化为 extractFromJSON，恰好返回一个值。
//
// 只允许出现一个 [*]：多层数组会让"一次请求对应哪些对象"这件事变得需要猜，
// 与其支持一个没人写得清的语义，不如直接报错。
func extractAllFromJSON(jsonStr, jsonPath string) ([]string, error) {
	arrayPath, itemPath, found := strings.Cut(jsonPath, "[*]")
	if !found {
		value, err := extractFromJSON(jsonStr, jsonPath)
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, fmt.Errorf("empty value at %s", jsonPath)
		}
		return []string{value}, nil
	}
	if strings.Contains(itemPath, "[*]") {
		return nil, fmt.Errorf("only one [*] is supported in jsonpath: %s", jsonPath)
	}
	if jsonStr == "" {
		return nil, fmt.Errorf("empty json")
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(jsonStr), &data); err != nil {
		return nil, err
	}
	node, err := walkJSONPath(data, arrayPath)
	if err != nil {
		return nil, err
	}
	items, ok := node.([]any)
	if !ok {
		return nil, fmt.Errorf("expected array at %s, got %T", arrayPath, node)
	}
	itemKey := strings.TrimPrefix(itemPath, ".")
	values := make([]string, 0, len(items))
	for i, item := range items {
		var value any = item
		if itemKey != "" {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("expected object at %s[%d], got %T", arrayPath, i, item)
			}
			value, err = walkJSONKeys(object, strings.Split(itemKey, "."))
			if err != nil {
				return nil, err
			}
		}
		text := strings.TrimSpace(fmt.Sprintf("%v", value))
		if text == "" {
			// 整批里有一条抽不出 id 就整体报错并重试：宁可整批重来，
			// 也不要静悄悄地少发一条事件——那正是本需求要根治的病。
			return nil, fmt.Errorf("empty value at %s[%d]%s", arrayPath, i, itemPath)
		}
		values = append(values, text)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("no values at %s", jsonPath)
	}
	return values, nil
}

// walkJSONPath 按 "$.a.b.c" 逐层下钻，返回末端的原始值（可能是标量，也可能是数组）。
func walkJSONPath(data map[string]any, jsonPath string) (any, error) {
	path := strings.TrimPrefix(jsonPath, "$.")
	if path == jsonPath {
		return nil, fmt.Errorf("invalid jsonpath: %s", jsonPath)
	}
	return walkJSONKeys(data, strings.Split(path, "."))
}

func walkJSONKeys(data map[string]any, parts []string) (any, error) {
	current := data
	for i, part := range parts {
		val, ok := current[part]
		if !ok {
			return nil, fmt.Errorf("key not found: %s", part)
		}
		if i == len(parts)-1 {
			return val, nil
		}
		nested, ok := val.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("expected object at %s, got %T", part, val)
		}
		current = nested
	}
	return nil, fmt.Errorf("path not resolved: %s", strings.Join(parts, "."))
}
