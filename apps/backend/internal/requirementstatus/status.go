// Package requirementstatus owns the exact historical status aliases shared by
// presentation, saved filters and SQL. It does not change lifecycle state codes.
package requirementstatus

import (
	"encoding/json"
	"sort"
	"strings"
)

const Version = "requirement-status-v3"

const ManualFollowupStatus = "进行中"

var aliases = map[string]string{
	"需求新建":   "新建",
	"PRD精化中": "设计中", "UI设计": "设计中", "UI设计中": "设计中", "文档生成中": "设计中", "方案确认中": "设计中", "需求设计": "设计中",
	"代码实现中": "开发中", "架构预研中": "开发中", "需求开发": "开发中",
	"QC验证中": "测试中", "UI 验收": "测试中", "回归测试中": "测试中", "用例详化中": "测试中", "逐模块测试中": "测试中", "需求测试": "测试中", "需求验收": "测试中", "需求验收中": "测试中", "验证进行中": "测试中", "验收中": "测试中",
	"收益评估中": "发布中", "收益评估": "发布中", "线上回归": "发布中", "线上验收": "发布中", "需求发布": "发布中", "设计中snow": "设计中", "设计中snow123": "设计中",
}

func DisplayNodeTitle(title string) string {
	if title == "需求新建" {
		return "新建"
	}
	return title
}

func Aliases() map[string]string {
	out := make(map[string]string, len(aliases))
	for k, v := range aliases {
		out[k] = v
	}
	return out
}
func Normalize(s string) string {
	if v, ok := aliases[s]; ok {
		return v
	}
	return s
}
func NormalizeValue(v any) any {
	switch x := v.(type) {
	case string:
		return Normalize(x)
	case []string:
		out := []string{}
		seen := map[string]bool{}
		for _, s := range x {
			s = Normalize(s)
			if !seen[s] {
				out = append(out, s)
				seen[s] = true
			}
		}
		return out
	case []any:
		out := []any{}
		seen := map[string]bool{}
		for _, v := range x {
			if s, ok := v.(string); ok {
				s = Normalize(s)
				if !seen[s] {
					out = append(out, s)
					seen[s] = true
				}
			} else {
				out = append(out, v)
			}
		}
		return out
	}
	return v
}

// SQL accepts a trusted SQL expression supplied by code, never user input.
func SQL(expr string) string {
	keys := make([]string, 0, len(aliases))
	for k := range aliases {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("(CASE " + expr)
	for _, k := range keys {
		b.WriteString(" WHEN '" + strings.ReplaceAll(k, "'", "''") + "' THEN '" + aliases[k] + "'")
	}
	b.WriteString(" ELSE " + expr + " END)")
	return b.String()
}

// FilterJSON only touches values of requirement current_visible_node predicates.
func FilterJSON(raw string) string {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	normalizeTree(v)
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return string(b)
}
func normalizeTree(v any) {
	switch x := v.(type) {
	case map[string]any:
		if x["field"] == "current_visible_node" {
			if dicts, ok := x["dicts"].(map[string]any); ok {
				next := map[string]any{}
				for key, value := range dicts {
					if label, ok := value.(string); ok {
						next[Normalize(key)] = Normalize(label)
					} else {
						next[Normalize(key)] = value
					}
				}
				x["dicts"] = next
			}
			if v, ok := x["value"]; ok {
				x["value"] = NormalizeValue(v)
			}
		}
		for _, v := range x {
			normalizeTree(v)
		}
	case []any:
		for _, v := range x {
			normalizeTree(v)
		}
	}
}

func FilterForEntity(entity, raw string) string {
	if entity != "requirement" {
		return raw
	}
	return FilterJSON(raw)
}
