package config

import (
	"errors"
	"fmt"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultName is the default public service name for ShipHelm Local Gateway.
	DefaultName = "shiphelm-gateway"
	// DefaultHost restricts the local HTTP listener strictly to IPv4 loopback.
	DefaultHost = "127.0.0.1"
	// DefaultPort is the default local HTTP port.
	DefaultPort = 18082
	// DefaultDataDirName is the user-scoped state directory under $HOME.
	DefaultDataDirName = ".shiphelm-gateway"
)

// Config 本地网关配置结构，对应 etc/gateway.example.yaml 或 ~/.shiphelm-gateway/config.json。
type Config struct {
	Environments               []protocol.GatewayEnvironment `json:",optional"`
	Name                       string                        `json:",optional"`
	Host                       string                        `json:",default=127.0.0.1"`
	Port                       int                           `json:",default=18082"`
	BackendURL                 string                        `json:",optional"`
	AllowedOrigins             []string                      `json:",optional"`
	ConversationAllowedOrigins []string                      `json:",optional"`
	// Explicit per-provider rollout; empty preserves the existing manual flow.
	ProviderSetupProviders []string  `json:",optional"`
	WorkingDir             string    `json:",optional"`
	MCP                    MCPConfig `json:",optional"`

	// Vibe Live 与本机管理接口鉴权配置（详见 internal/vibe 与 internal/lifecycle）。
	// SharedSecret：本机 loopback 管理接口与 /api/vibe/* 的 Bearer 鉴权密钥；
	//   缺失或为空时严格 fail-closed（拒绝启动/拒绝请求），不再允许空值跳过鉴权。
	//   桌面客户端或自托管用户可通过配置文件或 env SHIPHELM_SHARED_SECRET / BRIDGE_SHARED_SECRET 注入。
	// ClaudeBin：本机 claude CLI 路径（留空走 PATH 的 "claude"）。
	// VibeStatePath：recent/quota/autoApprove 落盘路径（留空 → ~/.shiphelm-gateway/vibe-state.json）。
	SharedSecret  string `json:",optional"`
	ClaudeBin     string `json:",optional"`
	VibeStatePath string `json:",optional"`
}

type MCPConfig struct {
	Registry         string `json:",optional"`
	PackageName      string `json:",optional"`
	BackendTimeoutMS int    `json:",default=10000"`
}

// Default 返回不依赖任何企业默认值的公开安全基础配置。
// 注意：BackendURL 与 SharedSecret 默认均为空，启动时必须显式配置，否则 fail-closed。
func Default() Config {
	return Config{
		Name:       DefaultName,
		Host:       DefaultHost,
		Port:       DefaultPort,
		BackendURL: "",
		WorkingDir: "",
		MCP: MCPConfig{
			Registry:         "",
			PackageName:      "",
			BackendTimeoutMS: 10000,
		},
	}
}

// DefaultDataDir 返回默认用户态数据目录（~/.shiphelm-gateway）。
func DefaultDataDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, DefaultDataDirName)
}

// Validate 对配置执行 fail-closed 启动前校验：
// - Host 必须严格为 127.0.0.1 loopback；
// - Port 必须在 [1, 65535]；
// - BackendURL 必须非空且为合法 http/https URL（不含嵌入凭据）；
// - AllowedOrigins / ConversationAllowedOrigins 必须为精确 scheme+host(+port) Origin，禁止通配符 *；
// - MCP.Registry 若非空必须为合法 http/https URL。
func (c *Config) Validate() error {
	if c == nil {
		return errors.New("配置为空")
	}

	if !protocol.ValidGatewayEnvironments(c.Environments) {
		return errors.New("Environments 配置无效")
	}
	host := strings.TrimSpace(c.Host)
	if host != DefaultHost {
		return fmt.Errorf("Host 必须严格绑定 loopback 地址 %s（当前为 %q）", DefaultHost, c.Host)
	}
	c.Host = host

	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("Port 必须在 1-65535 范围内（当前为 %d）", c.Port)
	}

	backendURL, err := ValidateHTTPURL(c.BackendURL, "BackendURL")
	if err != nil {
		return err
	}
	c.BackendURL = backendURL

	if len(c.AllowedOrigins) > 0 {
		normalized, err := NormalizeOrigins(c.AllowedOrigins)
		if err != nil {
			return fmt.Errorf("AllowedOrigins 配置无效: %w", err)
		}
		c.AllowedOrigins = normalized
	}

	if len(c.ConversationAllowedOrigins) > 0 {
		normalized, err := NormalizeOrigins(c.ConversationAllowedOrigins)
		if err != nil {
			return fmt.Errorf("ConversationAllowedOrigins 配置无效: %w", err)
		}
		c.ConversationAllowedOrigins = normalized
	}

	if strings.TrimSpace(c.MCP.Registry) != "" {
		registryURL, err := ValidateHTTPURL(c.MCP.Registry, "MCP.Registry")
		if err != nil {
			return err
		}
		c.MCP.Registry = registryURL
	}

	return nil
}

// ValidateHTTPURL 校验必填或显式提供的 HTTP(S) URL，拒绝空值、非 http(s) 协议或包含 userinfo 的地址。
func ValidateHTTPURL(raw, field string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%s 必须显式配置（不可为空，不提供默认企业地址）", field)
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" {
		return "", fmt.Errorf("%s 必须为合法的 http:// 或 https:// 地址", field)
	}
	if u.User != nil {
		return "", fmt.Errorf("%s 不得包含内嵌凭据", field)
	}
	return strings.TrimRight(trimmed, "/"), nil
}

// NormalizeOrigin 校验并规范化单个浏览器 Origin，强制精确匹配 scheme + host + port，禁止通配符 * 或路径/查询串。
func NormalizeOrigin(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("Origin 不能为空")
	}
	if strings.Contains(trimmed, "*") {
		return "", fmt.Errorf("禁止使用通配符 Origin: %q", raw)
	}
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("Origin 必须为精确的 scheme+host(+port) 格式: %q", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// NormalizeOrigins 批量校验并去重 Origin 列表。
func NormalizeOrigins(origins []string) ([]string, error) {
	seen := make(map[string]struct{}, len(origins))
	out := make([]string, 0, len(origins))
	for _, raw := range origins {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		norm, err := NormalizeOrigin(raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[norm]; exists {
			continue
		}
		seen[norm] = struct{}{}
		out = append(out, norm)
	}
	return out, nil
}
