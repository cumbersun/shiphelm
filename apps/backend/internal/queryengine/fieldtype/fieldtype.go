package fieldtype

// FieldType 统一定义（文档示例代码）
// 说明：该文件作为字段类型单一真源，供 requirements.md / 技术方案.md 引用。

type FieldType string

const (
	FieldNumber  FieldType = "number"
	FieldBoolean FieldType = "boolean"
	FieldText    FieldType = "text"
	FieldEnum    FieldType = "enum"
	FieldUser    FieldType = "user"
	FieldDate    FieldType = "date"
	// FieldDate 用于数据库 date 列（仅日期）；FieldTimestamptz 用于数据库 timestamptz 列（含时区/时分秒）。
	// 如果 timestamptz 列误用 FieldDate，可能出现时区换算后日期偏移导致的时间不一致问题。
	FieldTimestamptz FieldType = "timestamptz"
	FieldRelation    FieldType = "relation"
	FieldMine        FieldType = "mine"
	FieldKeyword     FieldType = "keyword"
	FieldOther       FieldType = "other"
)

type FieldTypeMeta struct {
	DataType    FieldType `json:"dataType"`
	DisplayName string    `json:"displayName"`
	Description string    `json:"description"`
}

var FieldTypeCatalog = map[FieldType]FieldTypeMeta{
	FieldNumber:  {DataType: FieldNumber, DisplayName: "数字", Description: "数值字段"},
	FieldBoolean: {DataType: FieldBoolean, DisplayName: "布尔", Description: "是或否"},
	FieldText: {
		DataType:    FieldText,
		DisplayName: "文本",
		Description: "自由文本字段，常用于 contains/equals。",
	},
	FieldEnum: {
		DataType:    FieldEnum,
		DisplayName: "选择",
		Description: "枚举字段，常用于 equals/in。",
	},
	FieldUser: {
		DataType:    FieldUser,
		DisplayName: "人员",
		Description: "人员维度字段，常用于 equals/in。",
	},
	FieldDate: {
		DataType:    FieldDate,
		DisplayName: "时间",
		Description: "时间字段(2026-07-16)，常用于 between/gte/lte。纯字符串比较",
	},
	FieldTimestamptz: {
		DataType:    FieldTimestamptz,
		DisplayName: "时间戳",
		Description: "时间戳字段（对应数据库 timestamptz，含时区/时分秒），常用于 between/gte/lte。",
	},
	FieldRelation: {
		DataType:    FieldRelation,
		DisplayName: "关系",
		Description: "跨实体关系字段，通常需要 JOIN。",
	},
	FieldMine: {
		DataType:    FieldMine,
		DisplayName: "与我相关",
		Description: "基于当前登录用户的快捷筛选字段（无需手动选人）。",
	},
	FieldKeyword: {
		DataType:    FieldKeyword,
		DisplayName: "关键词",
		Description: "全文关键词搜索，跨人员、需求、任务、Bug 名称模糊匹配。",
	},
	FieldOther: {
		DataType:    FieldOther,
		DisplayName: "其他",
		Description: "计算/聚合等特殊字段。",
	},
}
