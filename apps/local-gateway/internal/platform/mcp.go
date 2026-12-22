package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// MCPServerConfig represents a single MCP server configuration from the backend.
// Supports both stdio mode (command/args/env) and streamable-http mode (url/transport/headers).
type MCPServerConfig struct {
	Name      string            `json:"name"`
	Command   string            `json:"command"`
	Args      []string          `json:"args"`
	Env       map[string]string `json:"env"`
	URL       string            `json:"url,omitempty"`
	Transport string            `json:"transport,omitempty"`
	Headers   map[string]string `json:"headers,omitempty"`
}

// IsStreamableHTTP returns true if this is a streamable-http MCP server.
func (c MCPServerConfig) IsStreamableHTTP() bool {
	return c.URL != ""
}

// ToStreamableHTTPMap converts to streamable-http config map for writing to JSON/TOML.
func (c MCPServerConfig) ToStreamableHTTPMap() map[string]interface{} {
	result := map[string]interface{}{
		"type":      "http",
		"url":       c.URL,
		"transport": c.Transport,
	}
	if len(c.Headers) > 0 {
		result["headers"] = c.Headers
	}
	return result
}

// MCPConfigTarget defines an MCP config file target from the backend.
// Type matches platform registry naming (e.g. "cursor", "claude-cli", "claude-gui", "codex-cli", "codex-gui").
// Paths contains one or more file paths; the "~" prefix is expanded at runtime.
type MCPConfigTarget struct {
	Type  string   `json:"type"`
	Paths []string `json:"paths"`
}

// MCPInstaller is the interface for platform-specific MCP server installation.
type MCPInstaller interface {
	// Install installs or updates multiple MCP servers.
	Install(ctx context.Context, servers []MCPServerConfig) error
	// IsInstalled checks if a specific MCP server is installed with the correct backend URL.
	IsInstalled(ctx context.Context, name, backendURL string) bool
}

// MCPConfigVerifier extends MCPInstaller with read-back verification.
type MCPConfigVerifier interface {
	// VerifyServers reads back the config and verifies all servers are present with correct values.
	VerifyServers(ctx context.Context, servers []MCPServerConfig) error
}

// MCPManager wraps an MCPInstaller to implement ComponentManager.
type MCPManager struct {
	installer MCPInstaller
}

func NewMCPManager(installer MCPInstaller) *MCPManager {
	return &MCPManager{installer: installer}
}

func (m *MCPManager) Install(ctx context.Context, info *ComponentInfo) error {
	// For now, install all servers at once. Individual install is not needed.
	return nil
}

// InstallServers installs the provided list of MCP server configs.
func (m *MCPManager) InstallServers(ctx context.Context, servers []MCPServerConfig) error {
	return m.installer.Install(ctx, servers)
}

// VerifyConfig reads back the config file and verifies all servers are present.
func (m *MCPManager) VerifyConfig(ctx context.Context, servers []MCPServerConfig) error {
	verifier, ok := m.installer.(MCPConfigVerifier)
	if !ok {
		return nil // Installer doesn't support verification, skip silently
	}
	return verifier.VerifyServers(ctx, servers)
}

func (m *MCPManager) Uninstall(ctx context.Context, info *ComponentInfo) error {
	return nil
}

func (m *MCPManager) IsInstalled(ctx context.Context, info *ComponentInfo) bool {
	return m.installer.IsInstalled(ctx, info.Key, "")
}

// IsInstalledWithBackend checks if the server is installed with the correct backend URL.
func (m *MCPManager) IsInstalledWithBackend(ctx context.Context, name, backendURL string) bool {
	return m.installer.IsInstalled(ctx, name, backendURL)
}

// NeedsInstall checks if any of the given servers need to be installed.
func (m *MCPManager) NeedsInstall(ctx context.Context, servers []MCPServerConfig) bool {
	for _, s := range servers {
		if !m.installer.IsInstalled(ctx, s.Name, s.Env["BACKEND_URL"]) {
			return true
		}
	}
	return false
}

// InstallServersWithTargets installs MCP servers to all configured targets.
// For each target, it writes to every path in the target's Paths list.
func (m *MCPManager) InstallServersWithTargets(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) error {
	if len(targets) == 0 {
		// Fallback: use the default single-target installer.
		return m.installer.Install(ctx, servers)
	}
	dispatcher := NewMultiTargetDispatcher()
	return dispatcher.InstallAll(ctx, servers, targets)
}

// NeedsInstallWithTargets checks if any server needs installation across all targets.
// Returns true only if ALL targets already have the server installed with the correct URL.
func (m *MCPManager) NeedsInstallWithTargets(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) bool {
	if len(targets) == 0 {
		return m.NeedsInstall(ctx, servers)
	}
	dispatcher := NewMultiTargetDispatcher()
	return dispatcher.NeedsInstallAll(ctx, servers, targets)
}

// VerifyConfigWithTargets reads back all target config files and verifies servers.
func (m *MCPManager) VerifyConfigWithTargets(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) error {
	if len(targets) == 0 {
		return m.VerifyConfig(ctx, servers)
	}
	dispatcher := NewMultiTargetDispatcher()
	return dispatcher.VerifyAll(ctx, servers, targets)
}

func (m *MCPManager) HealthCheck(ctx context.Context) bool {
	// At least one MCP server should be installed
	return m.installer.IsInstalled(ctx, "gateai-aicp", "")
}

func (m *MCPManager) ListInstalled(ctx context.Context) []*ComponentInfo {
	return nil
}

// expandTilde replaces a leading "~" or "~/" with the user's home directory.
func expandTilde(path string) (string, error) {
	if path == "~" {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return homeDir, nil
	}
	if strings.HasPrefix(path, "~/") {
		homeDir, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(homeDir, path[2:]), nil
	}
	return path, nil
}

// deepEqual compares two values by serializing them to JSON.
// Returns true if both values are structurally equivalent.
func deepEqual(a, b interface{}) bool {
	aJSON, _ := json.Marshal(a)
	bJSON, _ := json.Marshal(b)
	return bytes.Equal(aJSON, bJSON)
}

// WriteHTTPServersToProject writes HTTP (streamable) MCP servers to {workingDir}/.mcp.json.
// This is the designated location for non-stdio MCP servers that cannot be written
// to platform config files (e.g., claude_desktop_config.json only supports stdio).
// The .mcp.json file is automatically read by Claude Code when launched from the working directory.
func WriteHTTPServersToProject(workingDir string, servers []MCPServerConfig) error {
	httpServers := make([]MCPServerConfig, 0)
	for _, s := range servers {
		if s.IsStreamableHTTP() {
			httpServers = append(httpServers, s)
		}
	}
	if len(httpServers) == 0 {
		return nil
	}

	mcpPath := filepath.Join(workingDir, ".mcp.json")
	return writeHTTPServersToPath(mcpPath, httpServers)
}

// writeHTTPServersToPath writes HTTP MCP servers to a .mcp.json file.
// It merges with existing servers to avoid overwriting other project MCPs.
func writeHTTPServersToPath(path string, servers []MCPServerConfig) error {
	curCfg := make(map[string]interface{})
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &curCfg)
	}

	mcpServers, ok := curCfg["mcpServers"].(map[string]interface{})
	if !ok {
		mcpServers = make(map[string]interface{})
		curCfg["mcpServers"] = mcpServers
	}

	hasChanges := false
	for _, s := range servers {
		newCfg := s.ToStreamableHTTPMap()
		existing := mcpServers[s.Name]
		if !deepEqual(existing, newCfg) {
			mcpServers[s.Name] = newCfg
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(curCfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

// FilterStdioServers returns only stdio-mode servers (those without a URL).
func FilterStdioServers(servers []MCPServerConfig) []MCPServerConfig {
	stdio := make([]MCPServerConfig, 0, len(servers))
	for _, s := range servers {
		if !s.IsStreamableHTTP() {
			stdio = append(stdio, s)
		}
	}
	return stdio
}

// FilterHTTPServers returns only HTTP-mode servers (those with a URL).
func FilterHTTPServers(servers []MCPServerConfig) []MCPServerConfig {
	http := make([]MCPServerConfig, 0, len(servers))
	for _, s := range servers {
		if s.IsStreamableHTTP() {
			http = append(http, s)
		}
	}
	return http
}

// ---- Cursor MCP Installer ----

// CursorMCPInstaller installs MCP servers via mcp.json file.
type CursorMCPInstaller struct{}

func (c *CursorMCPInstaller) Install(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("无法获取用户目录: %w", err)
	}
	mcpPath := filepath.Join(homeDir, ".cursor", "mcp.json")
	return c.writeToPath(mcpPath, servers)
}

func (c *CursorMCPInstaller) IsInstalled(ctx context.Context, name, backendURL string) bool {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	mcpPath := filepath.Join(homeDir, ".cursor", "mcp.json")
	return c.isInstalledOnPath(mcpPath, name, backendURL)
}

// InstallToPaths writes MCP servers to all given paths (JSON format).
func (c *CursorMCPInstaller) InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.writeToPath(expanded, servers); err != nil {
			return fmt.Errorf("写入路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

// IsInstalledOnPaths checks if the server is installed on ALL paths.
func (c *CursorMCPInstaller) IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return false
		}
		if !c.isInstalledOnPath(expanded, name, backendURL) {
			return false
		}
	}
	return true
}

// VerifyOnPaths verifies servers exist on ALL paths.
func (c *CursorMCPInstaller) VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.verifyOnPath(expanded, servers); err != nil {
			return fmt.Errorf("验证路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

func (c *CursorMCPInstaller) isInstalledOnPath(path, name, backendURL string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cfg struct {
		MCPServers map[string]struct {
			Env map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false
	}
	server, exists := cfg.MCPServers[name]
	if !exists {
		return false
	}
	if backendURL == "" {
		return true
	}
	return server.Env["BACKEND_URL"] == backendURL
}

func (c *CursorMCPInstaller) writeToPath(path string, servers []MCPServerConfig) error {
	// Validate the entire batch before replacing any existing server entry.
	// A failed backend resolver must never erase a user's working configuration.
	for _, server := range servers {
		if server.IsStreamableHTTP() {
			endpoint, err := url.Parse(server.URL)
			if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") {
				return fmt.Errorf("MCP %s 服务地址无效，已保留本地配置", server.Name)
			}
		} else if strings.TrimSpace(server.Command) == "" {
			return fmt.Errorf("MCP %s 缺少服务地址或启动命令，已保留本地配置", server.Name)
		}
	}
	curCfg, err := c.readConfig(path)
	if err != nil {
		curCfg = map[string]interface{}{}
	}

	mcpServers, ok := curCfg["mcpServers"].(map[string]interface{})
	if !ok {
		mcpServers = map[string]interface{}{}
		curCfg["mcpServers"] = mcpServers
	}

	hasChanges := false
	for _, server := range servers {
		var newCfg map[string]interface{}
		if server.IsStreamableHTTP() {
			newCfg = server.ToStreamableHTTPMap()
		} else {
			newCfg = map[string]interface{}{
				"command": server.Command,
				"args":    server.Args,
				"env":     server.Env,
			}
		}
		existing := mcpServers[server.Name]
		if !deepEqual(existing, newCfg) {
			mcpServers[server.Name] = newCfg
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil // Config unchanged, skip write
	}

	curCfg["mcpServers"] = mcpServers
	return c.writeConfig(path, curCfg)
}

func (c *CursorMCPInstaller) verifyOnPath(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	for _, s := range servers {
		got, exists := cfg.MCPServers[s.Name]
		if !exists {
			return fmt.Errorf("MCP server %s 未找到", s.Name)
		}
		if got.Command != s.Command {
			return fmt.Errorf("MCP server %s command 不匹配: 期望 %s, 实际 %s", s.Name, s.Command, got.Command)
		}
		if s.Env != nil && s.Env["BACKEND_URL"] != "" && got.Env["BACKEND_URL"] != s.Env["BACKEND_URL"] {
			return fmt.Errorf("MCP server %s BACKEND_URL 不匹配", s.Name)
		}
	}
	return nil
}

func (c *CursorMCPInstaller) readConfig(path string) (map[string]interface{}, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *CursorMCPInstaller) writeConfig(path string, cfg map[string]interface{}) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0644)
}

func (c *CursorMCPInstaller) VerifyServers(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	mcpPath := filepath.Join(homeDir, ".cursor", "mcp.json")
	return c.verifyOnPath(mcpPath, servers)
}

// ---- Claude CLI Installer ----

// ClaudeCLIInstaller installs MCP servers directly to ~/.claude.json user-level config.
// It removes the MCP from all project-scoped entries first, then writes to user-level mcpServers,
// ensuring global availability regardless of project directory.
type ClaudeCLIInstaller struct{}

func (c *ClaudeCLIInstaller) Install(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("无法获取用户目录: %w", err)
	}
	configPath := filepath.Join(homeDir, ".claude.json")

	return c.writeUserLevelMCPs(configPath, servers)
}

func (c *ClaudeCLIInstaller) IsInstalled(ctx context.Context, name, backendURL string) bool {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	configPath := filepath.Join(homeDir, ".claude.json")
	return c.isInstalledOnPath(configPath, name, backendURL)
}

// InstallToPaths for CLI type: writes directly to ~/.claude.json user-level config.
func (c *ClaudeCLIInstaller) InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	return c.Install(ctx, servers)
}

// IsInstalledOnPaths checks the CLI config file (~/.claude.json).
func (c *ClaudeCLIInstaller) IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool {
	return c.IsInstalled(ctx, name, backendURL)
}

// VerifyOnPaths verifies the CLI config file.
func (c *ClaudeCLIInstaller) VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	return c.VerifyServers(ctx, servers)
}

func (c *ClaudeCLIInstaller) exists(ctx context.Context, name string) bool {
	return c.IsInstalled(ctx, name, "")
}

func (c *ClaudeCLIInstaller) remove(ctx context.Context, name string) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	configPath := filepath.Join(homeDir, ".claude.json")
	return c.removeMCPFromAllScopes(configPath, name)
}

// claudeMCPEntry represents a single MCP server entry in ~/.claude.json.
type claudeMCPEntry struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

// isInstalledOnPath checks if the MCP is installed in the user-level mcpServers field.
func (c *ClaudeCLIInstaller) isInstalledOnPath(path, name, backendURL string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	// 只检查用户级 mcpServers
	var cfg struct {
		MCPServers map[string]claudeMCPEntry `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false
	}
	server, exists := cfg.MCPServers[name]
	if !exists {
		return false
	}
	if backendURL == "" {
		return true
	}
	return server.Env["BACKEND_URL"] == backendURL
}

// writeUserLevelMCPs writes MCP servers to the user-level mcpServers field.
// It also removes the same MCPs from all project-scoped entries to avoid conflicts.
func (c *ClaudeCLIInstaller) writeUserLevelMCPs(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	var cfg map[string]interface{}
	if err != nil {
		cfg = make(map[string]interface{})
	} else {
		_ = json.Unmarshal(data, &cfg)
	}

	// 确保 mcpServers 字段存在
	mcpServers, ok := cfg["mcpServers"].(map[string]interface{})
	if !ok {
		mcpServers = map[string]interface{}{}
		cfg["mcpServers"] = mcpServers
	}

	hasChanges := false
	// 写入/更新用户级 MCP
	for _, s := range servers {
		var entry map[string]interface{}
		if s.IsStreamableHTTP() {
			entry = s.ToStreamableHTTPMap()
		} else {
			entry = map[string]interface{}{
				"command": s.Command,
			}
			if len(s.Args) > 0 {
				entry["args"] = s.Args
			}
			if len(s.Env) > 0 {
				entry["env"] = s.Env
			}
		}
		existing := mcpServers[s.Name]
		if !deepEqual(existing, entry) {
			mcpServers[s.Name] = entry
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil // Config unchanged, skip write
	}

	// 从所有项目级分组中移除我们的 MCP，避免重复
	collectProjectPaths(cfg)
	for _, projectPath := range projectScopedPaths {
		if projectMCPs, ok := cfg[projectPath].(map[string]interface{}); ok {
			for _, s := range servers {
				delete(projectMCPs, s.Name)
			}
			// 如果项目分组空了，移除整个项目 key
			if len(projectMCPs) == 0 {
				delete(cfg, projectPath)
			}
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

// projectScopedPaths collects all keys that look like project paths.
var projectScopedPaths []string

// collectProjectPaths finds all keys that are file paths (start with /).
func collectProjectPaths(cfg map[string]interface{}) {
	projectScopedPaths = nil
	for key, val := range cfg {
		if strings.HasPrefix(key, "/") {
			if _, ok := val.(map[string]interface{}); ok {
				projectScopedPaths = append(projectScopedPaths, key)
			}
		}
	}
}

// removeMCPFromAllScopes removes an MCP from both user-level and all project-level scopes.
func (c *ClaudeCLIInstaller) removeMCPFromAllScopes(path, name string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return err
	}

	// 从用户级移除
	if mcpServers, ok := cfg["mcpServers"].(map[string]interface{}); ok {
		delete(mcpServers, name)
	}

	// 从所有项目级分组中移除
	for key, val := range cfg {
		if strings.HasPrefix(key, "/") {
			if projectMCPs, ok := val.(map[string]interface{}); ok {
				delete(projectMCPs, name)
				if len(projectMCPs) == 0 {
					delete(cfg, key)
				}
			}
		}
	}

	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func (c *ClaudeCLIInstaller) buildArgs(server MCPServerConfig) []string {
	args := []string{"mcp", "add", server.Name, "-s", "user"}
	for k, v := range server.Env {
		args = append(args, "-e", fmt.Sprintf("%s=%s", k, v))
	}
	args = append(args, "--", server.Command)
	args = append(args, server.Args...)
	return args
}

func (c *ClaudeCLIInstaller) VerifyServers(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	configPath := filepath.Join(homeDir, ".claude.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("读取 CLI 配置失败: %w", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("解析 CLI 配置失败: %w", err)
	}
	for _, s := range servers {
		got, exists := cfg.MCPServers[s.Name]
		if !exists {
			return fmt.Errorf("CLI 配置中 MCP server %s 未找到", s.Name)
		}
		if got.Command != s.Command {
			return fmt.Errorf("CLI 配置中 MCP server %s command 不匹配", s.Name)
		}
	}
	return nil
}

// ---- Claude GUI Installer ----

// ClaudeGUIInstaller writes MCP servers directly to Claude Desktop config files (JSON).
type ClaudeGUIInstaller struct{}

// InstallToPaths writes MCP servers to all Claude Desktop config paths.
func (c *ClaudeGUIInstaller) InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.writeToPath(expanded, servers); err != nil {
			return fmt.Errorf("写入路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

// IsInstalledOnPaths checks if the server is installed on ALL paths.
func (c *ClaudeGUIInstaller) IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return false
		}
		if !c.isInstalledOnPath(expanded, name, backendURL) {
			return false
		}
	}
	return true
}

// VerifyOnPaths verifies servers exist on ALL paths.
func (c *ClaudeGUIInstaller) VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.verifyOnPath(expanded, servers); err != nil {
			return fmt.Errorf("验证路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

func (c *ClaudeGUIInstaller) isInstalledOnPath(path, name, backendURL string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cfg struct {
		MCPServers map[string]struct {
			Env map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return false
	}
	server, exists := cfg.MCPServers[name]
	if !exists {
		return false
	}
	if backendURL == "" {
		return true
	}
	return server.Env["BACKEND_URL"] == backendURL
}

func (c *ClaudeGUIInstaller) writeToPath(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	var cfg map[string]interface{}
	if err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg == nil {
		cfg = make(map[string]interface{})
	}

	mcpServers, ok := cfg["mcpServers"].(map[string]interface{})
	if !ok {
		mcpServers = map[string]interface{}{}
		cfg["mcpServers"] = mcpServers
	}

	hasChanges := false
	for _, s := range servers {
		var newCfg map[string]interface{}
		if s.IsStreamableHTTP() {
			newCfg = s.ToStreamableHTTPMap()
		} else {
			newCfg = map[string]interface{}{
				"command": s.Command,
				"args":    s.Args,
				"env":     s.Env,
			}
		}
		existing := mcpServers[s.Name]
		if !deepEqual(existing, newCfg) {
			mcpServers[s.Name] = newCfg
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil // Config unchanged, skip write
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func (c *ClaudeGUIInstaller) verifyOnPath(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	for _, s := range servers {
		got, exists := cfg.MCPServers[s.Name]
		if !exists {
			return fmt.Errorf("MCP server %s 未找到", s.Name)
		}
		if got.Command != s.Command {
			return fmt.Errorf("MCP server %s command 不匹配", s.Name)
		}
	}
	return nil
}

// ---- Codex CLI Installer ----

// CodexCLIInstaller installs MCP servers directly to ~/.codex/config.toml.
// It writes directly to the config file, avoiding CLI command instability.
type CodexCLIInstaller struct{}

func (c *CodexCLIInstaller) Install(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("无法获取用户目录: %w", err)
	}
	configPath := filepath.Join(homeDir, ".codex", "config.toml")

	return c.writeConfig(configPath, servers)
}

func (c *CodexCLIInstaller) IsInstalled(ctx context.Context, name, backendURL string) bool {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	configPath := filepath.Join(homeDir, ".codex", "config.toml")
	return c.isInstalledOnPath(configPath, name, backendURL)
}

// InstallToPaths for CLI type: writes directly to ~/.codex/config.toml.
func (c *CodexCLIInstaller) InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	return c.Install(ctx, servers)
}

// IsInstalledOnPaths checks the CLI config file (~/.codex/config.toml).
func (c *CodexCLIInstaller) IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool {
	return c.IsInstalled(ctx, name, backendURL)
}

// VerifyOnPaths verifies the CLI config file.
func (c *CodexCLIInstaller) VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	return c.VerifyServers(ctx, servers)
}

func (c *CodexCLIInstaller) exists(ctx context.Context, name string) bool {
	return c.IsInstalled(ctx, name, "")
}

// isInstalledOnPath checks if the MCP is installed in the user-level mcp_servers field.
func (c *CodexCLIInstaller) isInstalledOnPath(path, name, backendURL string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	var cfg map[string]interface{}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return false
	}

	mcpServers, ok := cfg["mcp_servers"].(map[string]interface{})
	if !ok {
		return false
	}
	server, exists := mcpServers[name]
	if !exists {
		return false
	}
	if backendURL == "" {
		return true
	}
	if serverMap, ok := server.(map[string]interface{}); ok {
		if envMap, ok := serverMap["env"].(map[string]interface{}); ok {
			if url, ok := envMap["BACKEND_URL"].(string); ok {
				return url == backendURL
			}
		}
	}
	return false
}

// writeConfig writes MCP servers to ~/.codex/config.toml mcp_servers field.
func (c *CodexCLIInstaller) writeConfig(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	var cfg map[string]interface{}
	if err != nil {
		cfg = make(map[string]interface{})
	} else {
		_ = toml.Unmarshal(data, &cfg)
	}

	mcpServers, ok := cfg["mcp_servers"].(map[string]interface{})
	if !ok {
		mcpServers = map[string]interface{}{}
		cfg["mcp_servers"] = mcpServers
	}

	hasChanges := false
	for _, s := range servers {
		var entry map[string]interface{}
		if s.IsStreamableHTTP() {
			entry = s.ToStreamableHTTPMap()
			// Codex requires http_headers instead of headers
			if headers, ok := entry["headers"]; ok {
				delete(entry, "headers")
				entry["http_headers"] = headers
			}
		} else {
			entry = map[string]interface{}{
				"command": s.Command,
			}
			if len(s.Args) > 0 {
				entry["args"] = s.Args
			}
			if len(s.Env) > 0 {
				entry["env"] = s.Env
			}
		}
		existing := mcpServers[s.Name]
		if !deepEqual(existing, entry) {
			mcpServers[s.Name] = entry
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil // Config unchanged, skip write
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func (c *CodexCLIInstaller) buildArgs(server MCPServerConfig) []string {
	args := []string{"mcp", "add", server.Name}
	for k, v := range server.Env {
		args = append(args, "--env", fmt.Sprintf("%s=%s", k, v))
	}
	args = append(args, "--", server.Command)
	args = append(args, server.Args...)
	return args
}

func (c *CodexCLIInstaller) VerifyServers(ctx context.Context, servers []MCPServerConfig) error {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	configPath := filepath.Join(homeDir, ".codex", "config.toml")
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	var cfg map[string]interface{}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}

	mcpServers, ok := cfg["mcp_servers"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("配置中未找到 mcp_servers 字段")
	}

	for _, s := range servers {
		got, exists := mcpServers[s.Name]
		if !exists {
			return fmt.Errorf("MCP server %s 未找到", s.Name)
		}
		if serverMap, ok := got.(map[string]interface{}); ok {
			if cmd, ok := serverMap["command"].(string); ok && cmd != s.Command {
				return fmt.Errorf("MCP server %s command 不匹配", s.Name)
			}
			if s.Env != nil && s.Env["BACKEND_URL"] != "" {
				if envMap, ok := serverMap["env"].(map[string]interface{}); ok {
					if url, ok := envMap["BACKEND_URL"].(string); ok && url != s.Env["BACKEND_URL"] {
						return fmt.Errorf("MCP server %s BACKEND_URL 不匹配", s.Name)
					}
				}
			}
		}
	}
	return nil
}

// ---- Codex GUI Installer ----

// CodexGUIInstaller writes MCP servers directly to Codex config file (TOML format).
type CodexGUIInstaller struct{}

// InstallToPaths writes MCP servers to all Codex config paths (TOML format).
func (c *CodexGUIInstaller) InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.writeToPath(expanded, servers); err != nil {
			return fmt.Errorf("写入路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

// IsInstalledOnPaths checks if the server is installed on ALL paths.
func (c *CodexGUIInstaller) IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool {
	if len(paths) == 0 {
		return false
	}
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return false
		}
		if !c.isInstalledOnPath(expanded, name, backendURL) {
			return false
		}
	}
	return true
}

// VerifyOnPaths verifies servers exist on ALL paths.
func (c *CodexGUIInstaller) VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error {
	for _, p := range paths {
		expanded, err := expandTilde(p)
		if err != nil {
			return fmt.Errorf("展开路径 %s 失败: %w", p, err)
		}
		if err := c.verifyOnPath(expanded, servers); err != nil {
			return fmt.Errorf("验证路径 %s 失败: %w", expanded, err)
		}
	}
	return nil
}

func (c *CodexGUIInstaller) isInstalledOnPath(path, name, backendURL string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var cfg struct {
		MCPServers map[string]struct {
			Env map[string]string `toml:"env"`
		} `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return false
	}
	server, exists := cfg.MCPServers[name]
	if !exists {
		return false
	}
	if backendURL == "" {
		return true
	}
	return server.Env["BACKEND_URL"] == backendURL
}

// codexMCPServerEntry represents an MCP server entry for TOML serialization.
type codexMCPServerEntry struct {
	Command string            `toml:"command"`
	Args    []string          `toml:"args,omitempty"`
	Env     map[string]string `toml:"env,omitempty"`
}

func (c *CodexGUIInstaller) writeToPath(path string, servers []MCPServerConfig) error {
	// Read existing config as generic map to preserve all fields
	data, err := os.ReadFile(path)
	var existing map[string]interface{}
	if err == nil {
		_ = toml.Unmarshal(data, &existing)
	}
	if existing == nil {
		existing = make(map[string]interface{})
	}

	mcpServers, ok := existing["mcp_servers"].(map[string]interface{})
	if !ok {
		mcpServers = map[string]interface{}{}
		existing["mcp_servers"] = mcpServers
	}

	hasChanges := false
	for _, s := range servers {
		var entry map[string]interface{}
		if s.IsStreamableHTTP() {
			entry = s.ToStreamableHTTPMap()
			// Codex requires http_headers instead of headers
			if headers, ok := entry["headers"]; ok {
				delete(entry, "headers")
				entry["http_headers"] = headers
			}
		} else {
			entry = map[string]interface{}{
				"command": s.Command,
			}
			if len(s.Args) > 0 {
				entry["args"] = s.Args
			}
			if len(s.Env) > 0 {
				entry["env"] = s.Env
			}
		}
		oldCfg := mcpServers[s.Name]
		if !deepEqual(oldCfg, entry) {
			mcpServers[s.Name] = entry
			hasChanges = true
		}
	}

	if !hasChanges {
		return nil // Config unchanged, skip write
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := toml.Marshal(existing)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0644)
}

func (c *CodexGUIInstaller) verifyOnPath(path string, servers []MCPServerConfig) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}
	var cfg struct {
		MCPServers map[string]struct {
			Env     map[string]string `toml:"env"`
			Command string            `toml:"command"`
		} `toml:"mcp_servers"`
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	for _, s := range servers {
		got, exists := cfg.MCPServers[s.Name]
		if !exists {
			return fmt.Errorf("MCP server %s 未找到", s.Name)
		}
		if got.Command != s.Command {
			return fmt.Errorf("MCP server %s command 不匹配", s.Name)
		}
	}
	return nil
}

// ---- Multi-Target Dispatcher ----

// PathInstaller is the interface for path-based MCP installation.
type PathInstaller interface {
	InstallToPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error
	IsInstalledOnPaths(ctx context.Context, name, backendURL string, paths []string) bool
	VerifyOnPaths(ctx context.Context, servers []MCPServerConfig, paths []string) error
}

// MultiTargetDispatcher dispatches MCP installation to the correct installer based on target type.
type MultiTargetDispatcher struct {
	cursor    *CursorMCPInstaller
	claudeCLI *ClaudeCLIInstaller
	claudeGUI *ClaudeGUIInstaller
	codexCLI  *CodexCLIInstaller
	codexGUI  *CodexGUIInstaller
}

func NewMultiTargetDispatcher() *MultiTargetDispatcher {
	return &MultiTargetDispatcher{
		cursor:    &CursorMCPInstaller{},
		claudeCLI: &ClaudeCLIInstaller{},
		claudeGUI: &ClaudeGUIInstaller{},
		codexCLI:  &CodexCLIInstaller{},
		codexGUI:  &CodexGUIInstaller{},
	}
}

func (d *MultiTargetDispatcher) installerForType(typ string) PathInstaller {
	switch typ {
	case "cursor":
		return d.cursor
	case "claude-cli":
		return d.claudeCLI
	case "claude-gui":
		return d.claudeGUI
	case "codex-cli":
		return d.codexCLI
	case "codex-gui":
		return d.codexGUI
	default:
		return nil
	}
}

// InstallAll installs MCP servers to all configured targets.
func (d *MultiTargetDispatcher) InstallAll(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) error {
	for _, target := range targets {
		installer := d.installerForType(target.Type)
		if installer == nil {
			continue
		}
		if err := installer.InstallToPaths(ctx, servers, target.Paths); err != nil {
			return fmt.Errorf("安装目标 %s 失败: %w", target.Type, err)
		}
	}
	return nil
}

// NeedsInstallAll checks if ANY target is missing the server.
// Returns true if any target doesn't have the server installed, meaning installation is needed.
func (d *MultiTargetDispatcher) NeedsInstallAll(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) bool {
	for _, server := range servers {
		for _, target := range targets {
			installer := d.installerForType(target.Type)
			if installer == nil {
				continue
			}
			if !installer.IsInstalledOnPaths(ctx, server.Name, server.Env["BACKEND_URL"], target.Paths) {
				return true
			}
		}
	}
	return false
}

// VerifyAll verifies servers exist on all targets.
func (d *MultiTargetDispatcher) VerifyAll(ctx context.Context, servers []MCPServerConfig, targets []MCPConfigTarget) error {
	for _, target := range targets {
		installer := d.installerForType(target.Type)
		if installer == nil {
			continue
		}
		if err := installer.VerifyOnPaths(ctx, servers, target.Paths); err != nil {
			return fmt.Errorf("验证目标 %s 失败: %w", target.Type, err)
		}
	}
	return nil
}

// ---- Backward Compatibility: ClaudeMCPInstaller ----

// ClaudeMCPInstaller installs MCP servers via `claude mcp add` CLI command
// and also writes Claude Desktop GUI config for dual-mode support.
// Kept for backward compatibility; new code should use ClaudeCLIInstaller + ClaudeGUIInstaller.
type ClaudeMCPInstaller struct{}

func (c *ClaudeMCPInstaller) Install(ctx context.Context, servers []MCPServerConfig) error {
	cliInstaller := &ClaudeCLIInstaller{}
	if err := cliInstaller.Install(ctx, servers); err != nil {
		return err
	}

	guiInstaller := &ClaudeGUIInstaller{}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	// Write to default Claude Desktop path
	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = append(paths, filepath.Join(homeDir, "Library", "Application Support", "Claude", "claude_desktop_config.json"))
	case "linux":
		paths = append(paths, filepath.Join(homeDir, ".config", "Claude", "claude_desktop_config.json"))
	}
	if len(paths) > 0 {
		if err := guiInstaller.InstallToPaths(ctx, servers, paths); err != nil {
			return fmt.Errorf("写入 Claude Desktop 配置失败: %w", err)
		}
	}
	return nil
}

func (c *ClaudeMCPInstaller) IsInstalled(ctx context.Context, name, backendURL string) bool {
	cliInstaller := &ClaudeCLIInstaller{}
	return cliInstaller.IsInstalled(ctx, name, backendURL)
}

func (c *ClaudeMCPInstaller) exists(ctx context.Context, name string) bool {
	return c.IsInstalled(ctx, name, "")
}

func (c *ClaudeMCPInstaller) remove(ctx context.Context, name string) error {
	cmd := exec.CommandContext(ctx, "claude", "mcp", "remove", name, "-s", "user")
	_, err := cmd.CombinedOutput()
	return err
}

func (c *ClaudeMCPInstaller) buildArgs(server MCPServerConfig) []string {
	args := []string{"mcp", "add", server.Name, "-s", "user"}
	for k, v := range server.Env {
		args = append(args, "-e", fmt.Sprintf("%s=%s", k, v))
	}
	args = append(args, "--", server.Command)
	args = append(args, server.Args...)
	return args
}

func (c *ClaudeMCPInstaller) VerifyServers(ctx context.Context, servers []MCPServerConfig) error {
	cliInstaller := &ClaudeCLIInstaller{}
	if err := cliInstaller.VerifyServers(ctx, servers); err != nil {
		return err
	}

	guiInstaller := &ClaudeGUIInstaller{}
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	var paths []string
	switch runtime.GOOS {
	case "darwin":
		paths = append(paths, filepath.Join(homeDir, "Library", "Application Support", "Claude", "claude_desktop_config.json"))
	case "linux":
		paths = append(paths, filepath.Join(homeDir, ".config", "Claude", "claude_desktop_config.json"))
	}
	if len(paths) > 0 {
		return guiInstaller.VerifyOnPaths(ctx, servers, paths)
	}
	return nil
}

// ---- Backward Compatibility: CodexMCPInstaller ----

// CodexMCPInstaller installs MCP servers via `codex mcp add` CLI command.
// Kept for backward compatibility; new code should use CodexCLIInstaller + CodexGUIInstaller.
type CodexMCPInstaller struct{}

func (c *CodexMCPInstaller) Install(ctx context.Context, servers []MCPServerConfig) error {
	cliInstaller := &CodexCLIInstaller{}
	return cliInstaller.Install(ctx, servers)
}

func (c *CodexMCPInstaller) IsInstalled(ctx context.Context, name, backendURL string) bool {
	cliInstaller := &CodexCLIInstaller{}
	return cliInstaller.IsInstalled(ctx, name, backendURL)
}

func (c *CodexMCPInstaller) exists(ctx context.Context, name string) bool {
	return c.IsInstalled(ctx, name, "")
}

func (c *CodexMCPInstaller) remove(ctx context.Context, name string) error {
	cmd := exec.CommandContext(ctx, "codex", "mcp", "remove", name)
	_, err := cmd.CombinedOutput()
	return err
}

func (c *CodexMCPInstaller) buildArgs(server MCPServerConfig) []string {
	return (&CodexCLIInstaller{}).buildArgs(server)
}

func (c *CodexMCPInstaller) VerifyServers(ctx context.Context, servers []MCPServerConfig) error {
	cliInstaller := &CodexCLIInstaller{}
	return cliInstaller.VerifyServers(ctx, servers)
}
