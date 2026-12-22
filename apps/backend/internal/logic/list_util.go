package logic

import (
	"strconv"
	"strings"
)

// ListSortParams 通用列表排序参数。
// Spec: .ray/docs/contracts/FEAT-r001-requirement-list-sorting.spec.md
type ListSortParams struct {
	Field string // 排序字段，由各列表自行校验枚举
	Order string // "asc" | "desc"，非法值回退 "desc"
}

// NormalizeOrder 标准化排序方向，非法值回退 desc。
func (p ListSortParams) NormalizeOrder() string {
	if p.Order == "asc" {
		return "asc"
	}
	return "desc"
}

// IsDesc 是否为降序。
func (p ListSortParams) IsDesc() bool {
	return p.NormalizeOrder() == "desc"
}

// ListFilterParams 通用列表过滤参数（priority 多选 + 时间范围）。
type ListFilterParams struct {
	Priorities    []string // 多选优先级，空=不过滤
	UpdatedAtFrom int64    // Unix 秒，0=不限制
	UpdatedAtTo   int64    // Unix 秒，0=不限制
}

// MatchPriority 检查优先级是否匹配。Priorities 为空表示不过滤。
func (f ListFilterParams) MatchPriority(priority string) bool {
	if len(f.Priorities) == 0 {
		return true
	}
	for _, p := range f.Priorities {
		if p == priority {
			return true
		}
	}
	return false
}

// MatchUpdatedAt 检查更新时间是否在范围内。0 表示不限制对应方向。
func (f ListFilterParams) MatchUpdatedAt(updatedAt int64) bool {
	if f.UpdatedAtFrom != 0 && updatedAt < f.UpdatedAtFrom {
		return false
	}
	if f.UpdatedAtTo != 0 && updatedAt > f.UpdatedAtTo {
		return false
	}
	return true
}

// IsEmpty 当 Priorities 为空且时间范围两端均为 0 时返回 true，表示无过滤。
func (f ListFilterParams) IsEmpty() bool {
	return len(f.Priorities) == 0 && f.UpdatedAtFrom == 0 && f.UpdatedAtTo == 0
}

// PriorityWeight 优先级 → 排序权重。值越小越靠前。
var PriorityWeight = map[string]int{
	"P0": 0,
	"P1": 1,
	"P2": 2,
	"P3": 3,
}

// RequirementStatusWeight 需求状态 → 排序权重。
var RequirementStatusWeight = map[string]int{
	"in_progress": 0,
	"completed":   1,
	"terminated":  2,
}

// ProjectStatusWeight 项目状态 → 排序权重。
var ProjectStatusWeight = map[string]int{
	"TODO": 0,
	"DOING": 1,
	"DONE": 2,
}

// validPriorities 优先级合法枚举集合。
var validPriorities = map[string]bool{
	"P0": true,
	"P1": true,
	"P2": true,
	"P3": true,
}

// ParsePriorities 解析逗号分隔的优先级字符串，过滤非法值并去重。
// 全部非法或空输入返回 nil。
func ParsePriorities(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	seen := make(map[string]struct{}, 4)
	result := make([]string, 0, 4)
	for _, p := range strings.Split(raw, ",") {
		p = strings.ToUpper(strings.TrimSpace(p))
		if !validPriorities[p] {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		result = append(result, p)
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// ParseTimestamp 解析 Unix 秒级时间戳字符串。非法或空返回 0。
func ParseTimestamp(raw string) int64 {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

// weightOr 从权重表取值，key 不存在返回 fallback。
func weightOr(table map[string]int, key string, fallback int) int {
	if w, ok := table[key]; ok {
		return w
	}
	return fallback
}

// normalizeSortField 校验 sortField 是否在允许集合内，非法回退默认值。
func normalizeSortField(field string, allowed []string, defaultField string) string {
	field = strings.TrimSpace(field)
	if field == "" {
		return defaultField
	}
	for _, a := range allowed {
		if a == field {
			return field
		}
	}
	return defaultField
}
