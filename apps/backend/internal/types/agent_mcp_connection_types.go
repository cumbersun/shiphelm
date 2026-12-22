package types

// AgentMCPConnectionResponse 告诉页面「这个环境的 MCP 地址是什么」。
// 地址只能来自 backend 配置：页面域名与 MCP 域名并不相同，前端不得按 hostname 推导。
type AgentMCPConnectionResponse struct {
	Endpoint string `json:"endpoint"`
	// CursorEndpoint 是 Cursor 专用的兼容端点：Cursor 的工具名校验器不接受
	// codrive.bug.save 里的点号，只能用下划线别名端点。
	CursorEndpoint string `json:"cursor_endpoint"`
	Transport      string `json:"transport"`
	ServerName     string `json:"server_name"`
}

type AgentMCPToolInput struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty"`
}

type AgentMCPToolItem struct {
	Name                 string              `json:"name"`
	Title                string              `json:"title"`
	Description          string              `json:"description"`
	Domain               string              `json:"domain,omitempty"`
	Kind                 string              `json:"kind"`
	RequiresConfirmation bool                `json:"requires_confirmation"`
	Logic                string              `json:"logic,omitempty"`
	Inputs               []AgentMCPToolInput `json:"inputs"`
}

type AgentMCPToolCatalogResponse struct {
	Total int                `json:"total"`
	Tools []AgentMCPToolItem `json:"tools"`
}
