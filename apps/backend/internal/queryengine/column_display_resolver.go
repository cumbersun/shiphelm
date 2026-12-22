package queryengine

import "context"

// ColumnDisplay：列单元格怎么取原始值、怎么解析、前端怎么读字典。
// ① resolver（名词）→ 告知 search 用哪个 DictResolver
// ② dictKey → 告知前端读 search.dicts[dictKey]
type ColumnDisplay struct {
	JsonPath string           `json:"jsonPath"`
	Resolver *DictResolverRef `json:"-"`
	DictKey  string           `json:"dictKey,omitempty"`
}

// DictResolverType 列展示字典解析器类型；仅允许使用下方预定义常量。
type DictResolverType string

const (
	DictResolverTypeBusinessLine DictResolverType = "business_line"
	DictResolverTypePriority     DictResolverType = "priority"
	DictResolverTypeStatus       DictResolverType = "status"
	DictResolverTypeUser         DictResolverType = "user"
	DictResolverTypeEnum         DictResolverType = "enum"
	DictResolverTypeIteration    DictResolverType = "iteration"
	DictResolverTypeProject      DictResolverType = "project"
	DictResolverTypeRequirement  DictResolverType = "requirement"
	DictResolverTypeIdentity     DictResolverType = "identity"
	DictResolverTypeTag          DictResolverType = "tag"
	DictResolverTypeSpace        DictResolverType = "space"
)

type DictResolverRef struct {
	Type     DictResolverType `json:"type"`
	FieldKey string           `json:"fieldKey,omitempty"` // 参数化能力用（如 enum）；空则用 Field.Key
}

type ResolveArgs struct {
	Entity   string
	FieldKey string
}

// DictResolver：一批原始值 → 一本字典（与 ValueProvider / 筛选候选项正交）。
type DictResolver interface {
	Type() DictResolverType
	Resolve(ctx context.Context, values []string, args ResolveArgs) (map[string]string, error)
}
