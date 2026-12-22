package queryengine

import (
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

type FieldWriteCapability struct {
	Suggestible bool   `json:"suggestible"`
	Writable    bool   `json:"writable"`
	UpdateKey   string `json:"updateKey"`
	UpdateMode  string `json:"updateMode"`
	Required    bool   `json:"required"`
}

type RelatedField struct {
	Entity string   `json:"entity"`
	Fields []*Field `json:"fields"`
}

type Field struct {
	Related              *RelatedField         `json:"related,omitempty"`
	WriteCapability      *FieldWriteCapability `json:"writeCapability,omitempty"`
	ValueAliases         map[string]string     `json:"valueAliases,omitempty"`
	NormalizationVersion string                `json:"normalizationVersion,omitempty"`
	Key                  string                `json:"key"`
	Label                string                `json:"label"`
	DataType             fieldtype.FieldType   `json:"dataType"`
	Resolver             FieldResolver         `json:"-"` // 不暴露给页面
	Capability           FieldCapability       `json:"capability"`
	ValueProvider        *ValueProvider        `json:"valueProvider,omitempty"` // 仅当字段需要“候选值列表”时配置（如 enum/user/relation）；text/date/other 通常为 nil
	ColumnDisplay        *ColumnDisplay        `json:"columnDisplay,omitempty"` // 仅 Capability.Columnable=true 时配置
}

// SelectOptionMapping 定义如何从候选值接口响应中提取下拉选项。
type SelectOptionMapping struct {
	ListPath        string               `json:"listPath"`
	ValuePath       string               `json:"valuePath"`
	DisplayNamePath string               `json:"displayNamePath"`
	HasChild        bool                 `json:"hasChild"`
	NonSelectable   bool                 `json:"nonSelectable,omitempty"`
	Children        *SelectOptionMapping `json:"children,omitempty"`
}

// ValueProvider 定义字段候选值来源（enum/user/relation 常见）。
type ValueProvider struct {
	Endpoint      string              `json:"endpoint"`
	OptionMapping SelectOptionMapping `json:"optionMapping"`
}

// FieldCapability 定义字段在查询引擎中的能力边界。
type FieldCapability struct {
	Filterable      bool `json:"filterable"`
	Sortable        bool `json:"sortable"`
	FilterUIVisible bool `json:"filterUIVisible"`
	Groupable       bool `json:"groupable"`
	Aggregatable    bool `json:"aggregatable"`
	Columnable      bool `json:"columnable"` // 是否支持列表列展示；为 true 时 Field.ColumnDisplay 必填
	Editable        bool `json:"editable"`   // 是否支持列表列 inline 编辑
	// NullInclusiveInequality：不等于 / all_not_in 时把 NULL 视为命中。
	// 用于可空外键（如 bug.requirement_id）：「不等于 X」= 未关联 OR 关联了但不是 X。
	NullInclusiveInequality bool                    `json:"nullInclusiveInequality,omitempty"`
	Operators               []operator.OperatorMeta `json:"operators"`
}

type ResolveContext struct {
	ResourceAlias string `json:"resourceAlias"`
	// SortDirection 仅 Search 排序阶段填写（ASC/DESC）。其它路径可空。
	SortDirection string `json:"sortDirection,omitempty"`
}

type Join struct {
	Type  string `json:"type"`
	Table string `json:"table"`
	Alias string `json:"alias"`
	On    string `json:"on"`
}
