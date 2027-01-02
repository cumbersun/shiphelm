package types

// AbeeConfigResponse 前端 Abee 运行时配置（只读、无密钥）。
//
// 由 Nacos 下发，取代原先烤进前端构建参数的做法：三个环境切换 limen 助手只需改 Nacos
// 重启 api，不必重新构建前端镜像。
type AbeeConfigResponse struct {
	Limen AbeeLimenConfig `json:"limen"`
}

// AbeeLimenConfig Abee 走 limen 链路的前端可见配置。
type AbeeLimenConfig struct {
	// Enabled 表示当前生效配置下 /api/abee/limen/* 代理是否已配置就绪。
	// 仅基于当前生效配置判定，不向上游 Limen 发起网络探测；true 不代表上游实时健康。
	// 默认、无效或不完整配置下为 false，响应不暴露任何上游地址或凭据。
	Enabled bool `json:"enabled"`
	// AssistantID Codrive 自己的 limen 助手 id。limen 按它隔离会话历史，必须是
	// Codrive 专用助手，不能借用别的业务的助手（会双向污染）。未配置时为空串，
	// 前端会打 error 日志并退回"不带助手过滤"的旧行为。
	AssistantID string `json:"assistant_id"`
	// LegacyAssistantIDs 迁移期的旧助手 id 列表（可能为空数组，永不为 null）。前端据此
	// 额外拉一路老会话并入历史列表；为空表示迁移期已结束，前端不再发那路请求。
	LegacyAssistantIDs []string `json:"legacy_assistant_ids"`
}
