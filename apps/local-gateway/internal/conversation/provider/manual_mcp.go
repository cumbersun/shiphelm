package provider

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Read only server definitions. Permissions, hooks and other personal settings
// must not enter the platform's per-operation approval flow.
func readManualMCP(path string) (map[string]json.RawMessage, error) {
	servers := map[string]json.RawMessage{}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return servers, nil
	}
	if err != nil {
		return nil, errors.New("无法读取本机 MCP 配置")
	}
	var config struct {
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.Unmarshal(b, &config) != nil {
		return nil, errors.New("本机 MCP 配置格式无效")
	}
	for name, raw := range config.Servers {
		var entry map[string]any
		if name == "" || json.Unmarshal(raw, &entry) != nil || entry == nil {
			return nil, errors.New("本机 MCP 服务配置格式无效")
		}
		servers[name] = raw
	}
	return servers, nil
}

func manualMCPJSON(servers map[string]json.RawMessage) ([]byte, error) {
	return json.Marshal(map[string]any{"mcpServers": servers})
}

func claudeManualMCPFile(workspace string) (string, []string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", nil, errors.New("无法读取本机用户目录")
	}
	path := filepath.Join(home, ".claude.json")
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		path = filepath.Join(dir, ".claude.json")
	}
	servers, err := readManualMCP(path)
	if err != nil {
		return "", nil, err
	}
	// `claude mcp add` defaults to local scope in the personal config file.
	// Keep project-specific private definitions, but do not opt into repository
	// .mcp.json files or import hooks/permission allow rules.
	var personal struct {
		Disabled []string `json:"disabledMcpServers"`
		Projects map[string]struct {
			Servers  map[string]json.RawMessage `json:"mcpServers"`
			Disabled []string                   `json:"disabledMcpServers"`
		} `json:"projects"`
	}
	if data, readErr := os.ReadFile(path); readErr == nil {
		if json.Unmarshal(data, &personal) != nil {
			return "", nil, errors.New("本机 Claude MCP 配置格式无效")
		}
	} else if !os.IsNotExist(readErr) {
		return "", nil, errors.New("无法读取本机 Claude MCP 配置")
	}
	local := personal.Projects[filepath.Clean(workspace)]
	for name, raw := range local.Servers {
		var entry map[string]any
		if name == "" || json.Unmarshal(raw, &entry) != nil || entry == nil {
			return "", nil, errors.New("本机 Claude MCP 配置格式无效")
		}
		servers[name] = raw
	}
	for _, name := range append(personal.Disabled, local.Disabled...) {
		delete(servers, name)
	}
	if len(servers) == 0 {
		return "", nil, nil
	}
	data, err := manualMCPJSON(servers)
	if err != nil {
		return "", nil, err
	}
	file, err := os.CreateTemp("", "codriver-manual-mcp-*.json")
	if err != nil {
		return "", nil, errors.New("无法创建 MCP 私有配置")
	}
	if _, err = file.Write(data); err != nil {
		file.Close()
		os.Remove(file.Name())
		return "", nil, errors.New("无法保存 MCP 私有配置")
	}
	if err = file.Close(); err != nil {
		os.Remove(file.Name())
		return "", nil, errors.New("无法保存 MCP 私有配置")
	}
	names := make([]string, 0, len(servers))
	for name := range servers {
		names = append(names, name)
	}
	return file.Name(), names, nil
}

func manualMCPTool(tool string, names []string) bool {
	for _, name := range names {
		prefix := "mcp__" + name + "__"
		if strings.HasPrefix(tool, prefix) && len(tool) > len(prefix) {
			return true
		}
	}
	return false
}

// Cursor ACP does not reliably read CURSOR_CONFIG_DIR/mcp.json. Supply the
// private snapshot explicitly for both session/new and session/load.
func cursorManualMCPServers(path, workspace string) ([]any, error) {
	configs, err := readManualMCP(path)
	if err != nil {
		return nil, err
	}
	result := []any{}
	for name, raw := range configs {
		var c struct {
			Disabled bool              `json:"disabled"`
			Type     string            `json:"type"`
			URL      string            `json:"url"`
			Command  string            `json:"command"`
			Args     []string          `json:"args"`
			Env      map[string]string `json:"env"`
			Headers  map[string]string `json:"headers"`
		}
		if json.Unmarshal(raw, &c) != nil {
			return nil, errors.New("Cursor MCP 配置格式无效")
		}
		if c.Disabled {
			continue
		}
		expand := func(value string) (string, error) { return expandCursorMCPValue(value, workspace) }
		pairs := func(values map[string]string) ([]any, error) {
			items := []any{}
			for key, value := range values {
				expanded, err := expand(value)
				if err != nil {
					return nil, err
				}
				items = append(items, map[string]string{"name": key, "value": expanded})
			}
			return items, nil
		}
		if c.URL != "" {
			transport := c.Type
			if transport == "" || transport == "streamable-http" {
				transport = "http"
			}
			if transport != "http" && transport != "sse" {
				return nil, errors.New("Cursor MCP 远程传输类型不支持")
			}
			url, err := expand(c.URL)
			if err != nil {
				return nil, err
			}
			headers, err := pairs(c.Headers)
			if err != nil {
				return nil, err
			}
			result = append(result, map[string]any{"name": name, "type": transport, "url": url, "headers": headers})
		} else {
			if c.Command == "" {
				return nil, errors.New("Cursor MCP 缺少 command 或 url")
			}
			command, err := expand(c.Command)
			if err != nil {
				return nil, err
			}
			args := []string{}
			for _, arg := range c.Args {
				value, err := expand(arg)
				if err != nil {
					return nil, err
				}
				args = append(args, value)
			}
			env, err := pairs(c.Env)
			if err != nil {
				return nil, err
			}
			result = append(result, map[string]any{"name": name, "command": command, "args": args, "env": env})
		}
	}
	return result, nil
}

func expandCursorMCPValue(value, workspace string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.New("无法读取本机用户目录")
	}
	value = strings.ReplaceAll(strings.ReplaceAll(value, "${workspaceFolder}", workspace), "${userHome}", home)
	for start := strings.Index(value, "${env:"); start >= 0; start = strings.Index(value, "${env:") {
		end := strings.Index(value[start:], "}")
		if end < 0 {
			return "", errors.New("Cursor MCP 环境变量表达式无效")
		}
		end += start
		replacement, ok := os.LookupEnv(value[start+6 : end])
		if !ok {
			return "", errors.New("Cursor MCP 所需环境变量未设置")
		}
		// Expand each reference once; values are literal, never shell commands.
		tail, err := expandCursorMCPValue(value[end+1:], workspace)
		if err != nil {
			return "", err
		}
		return value[:start] + replacement + tail, nil
	}
	return value, nil
}
