package types

// AgentEnumListRequest 是 Agent 查询任意实体可配置枚举的受控参数。
// entity_type 必填；keys 省略时返回该实体当前启用的全部枚举字段。
type AgentEnumListRequest struct {
	EntityType string   `json:"entity_type"`
	Keys       []string `json:"keys,omitempty"`
	// SpaceID 只在 keys 含 "tags" 时用到：标签是按空间维护的，不是全局枚举表。
	SpaceID string `json:"space_id,omitempty"`
}

// AgentTagOption 是一个空间标签（REQ-3774 G-2 扩参）。
// 挂在 enum.list 下而不是另开工具：对模型来说"这个字段有哪些可选值"是同一个问题。
type AgentTagOption struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
}

type AgentEnumItem struct {
	ItemKey string `json:"item_key"`
	CnValue string `json:"cn_value"`
	EnValue string `json:"en_value"`
	// IsDefault 标记"从描述里推不出来时该用哪一项"（F13）。
	// system_prompt 明确要求模型「推不出就取 is_default=true 的那项」，
	// 但此前这个标志只到 model 层、没有透出给模型——规则在工具层无法执行。
	// 2026-08-31 真机实测：批量建 Bug 的 severity 从"渲染异常"这类描述推不出等级，
	// 模型找不到默认项就整个字段不填，每次都要先撞一次 VALIDATION_FAILED 再重试。
	IsDefault bool `json:"is_default"`
}

type AgentEnumField struct {
	FieldKey string          `json:"field_key"`
	Items    []AgentEnumItem `json:"items"`
}

type AgentEnumListResponse struct {
	Fields []AgentEnumField `json:"fields"`
	// Tags 只在 keys 含 "tags" 时有值。标签不在枚举表里，是按空间维护的，
	// 所以单独一栏而不是硬塞进 fields——塞进去会让 item_key/cn_value 这些字段名说谎。
	Tags []AgentTagOption `json:"tags,omitempty"`
}
