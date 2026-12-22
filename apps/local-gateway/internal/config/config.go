package config

// Config 本地网关配置结构，对应 etc/gateway-local.yaml
type Config struct {
	Name                       string   `json:",optional"`
	Host                       string   `json:",default=127.0.0.1"`
	Port                       int      `json:",default=18082"`
	BackendURL                 string   `json:",default=http://gate-codriver.fulltrust.link"`
	AllowedOrigins             []string `json:",optional"`
	ConversationAllowedOrigins []string `json:",optional"`
	// Explicit per-provider rollout; empty preserves the existing manual flow.
	ProviderSetupProviders []string  `json:",optional"`
	WorkingDir             string    `json:",optional"`
	MCP                    MCPConfig `json:",optional"`

	// Vibe Live 相关（详见 internal/vibe）。
	// SharedSecret：/api/vibe/* 的 Bearer 鉴权密钥，留空则不鉴权（仅开发）。
	//   桌面客户端启动 gateway 时随机生成并经 env BRIDGE_SHARED_SECRET 注入。
	// ClaudeBin：本机 claude CLI 路径（留空走 PATH 的 "claude"）。
	// VibeStatePath：recent/quota/autoApprove 落盘路径（留空 → ~/.gate-codriver/vibe-state.json）。
	SharedSecret  string `json:",optional"`
	ClaudeBin     string `json:",optional"`
	VibeStatePath string `json:",optional"`
}

type MCPConfig struct {
	Registry         string `json:",default=https://gateio-registry.fulltrust.link"`
	PackageName      string `json:",default=@gateio/aicp-mcp-server"`
	BackendTimeoutMS int    `json:",default=10000"`
}

// Default 返回完全默认的配置值（不依赖任何配置文件）
func Default() Config {
	return Config{
		Name:       "aicp-local-gateway",
		Host:       "127.0.0.1",
		Port:       18082,
		BackendURL: "http://gate-codriver.fulltrust.link",
		WorkingDir: "",
		MCP: MCPConfig{
			Registry:         "https://gateio-registry.fulltrust.link",
			PackageName:      "@gateio/aicp-mcp-server",
			BackendTimeoutMS: 10000,
		},
	}
}
