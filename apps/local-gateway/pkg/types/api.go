package types

// APIResp 统一信封响应。
type APIResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// APIError 错误响应（不包 data 层）。
type APIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ---- Data 结构 ----

// HealthData 健康检查数据。
type HealthData struct {
	Status  string `json:"status"`
	Version string `json:"version"`
}

// LaunchData 启动任务数据。
type LaunchData struct {
	TaskID  string `json:"task_id"`
	Message string `json:"message"`
	Action  string `json:"action"` // launched / launching / focused / continued
}

// EnableData 代理开关数据。
type EnableData struct {
	Enabled bool `json:"enabled"`
}

// PlatformStatus 平台状态。
type PlatformStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`         // installed / not_installed / error
	Mode   string `json:"mode,omitempty"` // cli / gui，留空表示兼容旧版
}

// StatusData 代理状态数据。
type StatusData struct {
	MaintenanceProtocol int              `json:"maintenance_protocol,omitempty"`
	Enabled             bool             `json:"enabled"`
	GatewayVersion      string           `json:"gateway_version"`
	LatestVersion       string           `json:"latest_version,omitempty"`
	WarnVersion         string           `json:"warn_version,omitempty"`
	FatalVersion        string           `json:"fatal_version,omitempty"`
	WarnMessage         string           `json:"warn_message,omitempty"`
	FatalMessage        string           `json:"fatal_message,omitempty"`
	UpdateCommand       string           `json:"update_command,omitempty"`
	Platforms           []PlatformStatus `json:"platforms"`
	NexusMCP            NexusMCPStatus   `json:"nexus_mcp"`
}

// NexusMCPStatus reports whether Nexus MCP context access appears configured.
type NexusMCPStatus struct {
	Status          string `json:"status"` // ready / needs_token / token_expired / permission_denied / search_unavailable / mcp_unavailable
	Error           string `json:"error,omitempty"`
	HostConfigured  bool   `json:"host_configured"`
	TokenConfigured bool   `json:"token_configured"`
	SearchHealth    string `json:"search_health,omitempty"`
	DoctorStatus    string `json:"doctor_status,omitempty"`
	HealthCheckMode string `json:"health_check_mode,omitempty"`
}

// UpgradeData 升级数据。
type UpgradeData struct {
	ResourceType string `json:"resource_type"`
	TaskID       string `json:"task_id,omitempty"`
	FromVersion  string `json:"from_version,omitempty"`
	ToVersion    string `json:"to_version,omitempty"`
}

// SkillInstallStatus 单个 Skill 安装状态。
type SkillInstallStatus struct {
	SkillKey string `json:"skill_key"`
	Name     string `json:"name"`
	Status   string `json:"status"` // installing / success / failed / skipped
	Error    string `json:"error,omitempty"`
}

// PluginInstallStatus 单个 Plugin 安装状态。
type PluginInstallStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // installing / success / failed / skipped
	Error  string `json:"error,omitempty"`
}

// MCPInstallStatus 单个 MCP 安装状态。
type MCPInstallStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"` // installing / success / failed / skipped
	Error  string `json:"error,omitempty"`
}

// TaskProgressData 任务进度数据。
type TaskProgressData struct {
	TaskID         string                `json:"task_id"`
	Status         string                `json:"status"`   // running / success / failed
	Stage          string                `json:"stage"`    // initializing / executing / completed
	Progress       int                   `json:"progress"` // 0-100
	Platform       string                `json:"platform"`
	StartedAt      string                `json:"started_at"`
	Error          string                `json:"error"`
	SkillInstalls  []SkillInstallStatus  `json:"skill_installs,omitempty"`  // Skill 安装详情
	PluginInstalls []PluginInstallStatus `json:"plugin_installs,omitempty"` // Plugin 安装详情
	MCPInstalls    []MCPInstallStatus    `json:"mcp_installs,omitempty"`    // MCP 安装详情
}

// VersionData 版本数据。
type VersionData struct {
	LocalVersion    string `json:"local_version"`
	RemoteVersion   string `json:"remote_version"`
	HasUpdate       bool   `json:"has_update"`
	UpdateStatus    string `json:"update_status"` // normal / warning / fatal
	UpdateMessageZH string `json:"update_message_zh"`
	UpdateCommand   string `json:"update_command,omitempty"`
	BuildTime       string `json:"build_time"`
	Commit          string `json:"commit"`
}

// ---- 旧类型兼容 ----

// LaunchRequest 前端发起的多平台 Agent 启动请求
type LaunchRequest struct {
	Platform      string `json:"platform"`                  // "cursor" | "claude" | "claude-gui" | "codex" | "codex-gui"
	ReqID         string `json:"reqId"`                     // 需求 ID
	CardID        string `json:"cardId"`                    // 卡片 ID
	TaskID        string `json:"task_id"`                   // 任务 ID
	SkillKey      string `json:"skillKey"`                  // Skill 标识
	Prompt        string `json:"prompt"`                    // 可选的用户补充提示；为空时由 gateway 拉取后端最终 prompt，续执行时仍可带入原会话
	Folder        string `json:"folder"`                    // 工作目录，GUI 平台通过 deeplink 传入，默认空则指向 ~/ 用户目录
	SessionAction string `json:"session_action,omitempty"`  // focus: 仅返回会话；continue: 在原会话带入首次完整 prompt
	SessionTaskID string `json:"session_task_id,omitempty"` // 新执行记录续用哪个历史 task 的本地会话
}

// EnableGatewayRequest 设置代理开关状态
type EnableGatewayRequest struct {
	Enabled bool `json:"enabled"`
}

// UpgradeRequest 触发升级请求参数（Query 参数）
type UpgradeRequest struct {
	ResourceType string `json:"resource_type"` // cli / skill / mcp
	ResourceID   string `json:"resource_id"`   // skill_id 或 mcp_name
}

// GatewayConfigResponse 网关配置响应（云端 API）
type GatewayConfigResponse struct {
	GatewayURL       string `json:"gateway_url"`
	InstallCommand   string `json:"install_command"`
	UninstallCommand string `json:"uninstall_command"`
}

// SetGatewayConfigRequest 设置代理地址请求
type SetGatewayConfigRequest struct {
	GatewayURL string `json:"gateway_url"`
}

// WorkspaceRequest 设置卡片工作目录请求
type WorkspaceRequest struct {
	CardID     string `json:"card_id"`
	WorkingDir string `json:"working_dir"`
}

// WorkspaceData 卡片工作目录数据
type WorkspaceData struct {
	CardID     string `json:"card_id"`
	WorkingDir string `json:"working_dir"`
}

// ChatMessage 单条对话消息
type ChatMessage struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
}

// ToolParameterDef 单个工具参数的说明
type ToolParameterDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolDefinition 可供 Claude 调用的工具定义
type ToolDefinition struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Parameters  []ToolParameterDef `json:"parameters,omitempty"`
}

// ChatRequest AI 对话请求
type ChatRequest struct {
	Messages      []ChatMessage `json:"messages"`
	SystemContext string        `json:"system_context,omitempty"`
	// Tools 当非空时，gateway 会将工具定义追加到系统提示中，由 Claude 决定是否使用
	Tools []ToolDefinition `json:"tools,omitempty"`
}

// UsageWindow 单窗口额度（如 5 小时 / 本周）。
type UsageWindow struct {
	UsedPercent      float64 `json:"used_percent"`
	RemainingPercent float64 `json:"remaining_percent"`
	WindowMinutes    int     `json:"window_minutes,omitempty"`
	ResetsAt         string  `json:"resets_at,omitempty"`
	Label            string  `json:"label"`
}

// ProviderUsage 单个 Agent 的额度快照。
type ProviderUsage struct {
	Available bool         `json:"available"`
	PlanType  string       `json:"plan_type,omitempty"`
	Primary   *UsageWindow `json:"primary,omitempty"`
	Secondary *UsageWindow `json:"secondary,omitempty"`
	Source    string       `json:"source,omitempty"`
	Message   string       `json:"message,omitempty"`
	FetchedAt string       `json:"fetched_at,omitempty"`
}

// UsageData GET /api/usage 响应体。
type UsageData struct {
	Claude ProviderUsage `json:"claude"`
	Codex  ProviderUsage `json:"codex"`
	Cursor ProviderUsage `json:"cursor"`
}

// ---- 文件系统 API ----

// FSListRequest 目录列表请求。
type FSListRequest struct {
	Path  string `json:"path"`            // 必填：目录绝对路径，支持 ~ 展开
	Depth int    `json:"depth,omitempty"` // 递归深度，默认 1，最大 3
	Sort  string `json:"sort,omitempty"`  // 排序：name/time/size/type，默认 name
	Limit int    `json:"limit,omitempty"` // 每层最大条目数，默认 1000
	All   bool   `json:"all,omitempty"`   // 是否显示隐藏文件，默认 false
}

// FSListData 目录列表响应数据。
type FSListData struct {
	CWD      string     `json:"cwd"`
	Count    int        `json:"count"`
	Children []*FSEntry `json:"children"`
}

// FSEntry 目录条目。
type FSEntry struct {
	Name     string     `json:"name"`
	Type     string     `json:"type"` // dir/file/symlink
	Path     string     `json:"path"`
	Target   string     `json:"target,omitempty"` // 仅 symlink 有值
	MTime    string     `json:"mtime,omitempty"`
	Mode     string     `json:"mode,omitempty"`
	Children []*FSEntry `json:"children,omitempty"` // 仅 dir 有值
}
