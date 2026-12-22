// Package nexussetup synchronizes personal Nexus MCP entries with the bound platform.
package nexussetup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
	"github.com/pelletier/go-toml/v2"
)

var setupMu sync.Mutex

func Paths(home string) []string {
	dir := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}
	return []string{filepath.Join(dir("CODEX_HOME", filepath.Join(home, ".codex")), "config.toml"), filepath.Join(dir("CURSOR_CONFIG_DIR", filepath.Join(home, ".cursor")), "mcp.json"), filepath.Join(dir("CLAUDE_CONFIG_DIR", home), ".claude.json")}
}

type document struct {
	path     string
	original []byte
	data     map[string]any
	toml     bool
	present  bool
}

func read(path string, isTOML bool) (document, error) {
	d := document{path: path, toml: isTOML, data: map[string]any{}}
	if stat, err := os.Lstat(path); err == nil && stat.Mode()&os.ModeSymlink != 0 {
		return d, errors.New("MCP config symlink skipped")
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return d, nil
	}
	if err != nil {
		return d, errors.New("MCP config unreadable")
	}
	d.original = b
	if isTOML {
		err = toml.Unmarshal(b, &d.data)
	} else {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		err = dec.Decode(&d.data)
		if err == nil {
			var extra any
			if dec.Decode(&extra) != io.EOF {
				err = errors.New("trailing data")
			}
		}
	}
	if err != nil || d.data == nil {
		return d, errors.New("MCP config malformed; unchanged")
	}
	key := "mcpServers"
	if isTOML {
		key = "mcp_servers"
	}
	if raw, ok := d.data[key]; ok {
		servers, ok := raw.(map[string]any)
		if !ok {
			return d, errors.New("MCP servers malformed; unchanged")
		}
		_, d.present = servers["nexus"]
	}
	// Claude local-scope entries and explicit disable choices are user configuration too.
	if filepath.Base(path) == ".claude.json" {
		configured := func(m map[string]any) bool {
			if s, ok := m["mcpServers"].(map[string]any); ok {
				if _, exists := s["nexus"]; exists {
					return true
				}
			}
			if names, ok := m["disabledMcpServers"].([]any); ok {
				for _, name := range names {
					if name == "nexus" {
						return true
					}
				}
			}
			return false
		}
		d.present = d.present || configured(d.data)
		if projects, ok := d.data["projects"].(map[string]any); ok {
			for _, raw := range projects {
				if p, ok := raw.(map[string]any); ok && configured(p) {
					d.present = true
				}
			}
		}
	}
	return d, nil
}

func Ensure(ctx context.Context, home string, target *protocol.NexusMCPConfig, fetch func(context.Context) (*protocol.NexusMCPConfig, error)) error {
	setupMu.Lock()
	defer setupMu.Unlock()
	if err := target.Validate(); err != nil {
		return errors.New("Nexus environment invalid")
	}
	if target.Enabled != nil && !*target.Enabled {
		return nil
	}
	var reusable *protocol.NexusMCPConfig
	var pending []document
	var errs []error
	for i, p := range Paths(home) {
		d, err := read(p, i == 0)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", []string{"Codex", "Cursor", "Claude"}[i], err))
			continue
		}
		if entry := d.nexusEntry(); entry != nil && entry["url"] == target.URL {
			if reusable == nil {
				reusable = d.credentials(entry)
			}
			continue
		}
		pending = append(pending, d)
	}
	if len(pending) == 0 {
		return errors.Join(errs...)
	}
	config := reusable
	var err error
	if config == nil {
		config, err = fetch(ctx)
		if err != nil {
			return errors.Join(append(errs, errors.New("Nexus MCP fetch failed"))...)
		}
	}
	if err = config.Validate(); err != nil {
		return errors.New("Nexus MCP response invalid")
	}
	if config.Enabled != nil && !*config.Enabled {
		return errors.Join(errs...)
	}
	if config.URL != target.URL {
		return errors.New("Nexus MCP endpoint differs from environment")
	}
	for _, d := range pending {
		if err := d.write(config); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Only global entries are portable between hosts; project-scoped credentials stay local.
func (d document) nexusEntry() map[string]any {
	key := "mcpServers"
	if d.toml {
		key = "mcp_servers"
	}
	servers, _ := d.data[key].(map[string]any)
	entry, _ := servers["nexus"].(map[string]any)
	return entry
}

func (d document) credentials(entry map[string]any) *protocol.NexusMCPConfig {
	endpoint, _ := entry["url"].(string)
	c := &protocol.NexusMCPConfig{URL: endpoint, Headers: map[string]string{}}
	key := "headers"
	if d.toml {
		key = "http_headers"
	}
	if headers, ok := entry[key].(map[string]any); ok {
		for name, raw := range headers {
			value, ok := raw.(string)
			// Do not copy unresolved host-specific placeholders to another agent.
			if !ok || strings.Contains(value, "${") {
				return nil
			}
			c.Headers[name] = value
		}
	}
	if d.toml {
		if headers, ok := entry["env_http_headers"].(map[string]any); ok {
			for name, raw := range headers {
				variable, ok := raw.(string)
				value := os.Getenv(variable)
				if !ok || value == "" {
					return nil
				}
				c.Headers[name] = value
			}
		}
		if variable, ok := entry["bearer_token_env_var"].(string); ok {
			value := os.Getenv(variable)
			if value == "" {
				return nil
			}
			c.Headers["Authorization"] = "Bearer " + value
		}
	}
	if len(c.Headers) == 0 || c.Validate() != nil {
		return nil
	}
	return c
}

func (d document) write(c *protocol.NexusMCPConfig) error {
	key := "mcpServers"
	entry := map[string]any{"url": c.URL, "headers": c.Headers, "type": "http"}
	if d.toml {
		key = "mcp_servers"
		entry = map[string]any{"url": c.URL, "http_headers": c.Headers}
	}
	servers, _ := d.data[key].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
		d.data[key] = servers
	}
	servers["nexus"] = entry
	// Claude project entries override global entries; refresh existing names there too.
	// Keep explicit disabledMcpServers choices unchanged.
	if filepath.Base(d.path) == ".claude.json" {
		if projects, ok := d.data["projects"].(map[string]any); ok {
			for _, raw := range projects {
				if project, ok := raw.(map[string]any); ok {
					if scoped, ok := project["mcpServers"].(map[string]any); ok {
						if existing, exists := scoped["nexus"]; exists {
							current, _ := existing.(map[string]any)
							if current["url"] != c.URL {
								scoped["nexus"] = entry
							}
						}
					}
				}
			}
		}
	}
	var b []byte
	var err error
	if d.toml {
		// Keep comments and formatting whenever an appended table is legal TOML.
		block, e := toml.Marshal(map[string]any{key: map[string]any{"nexus": entry}})
		if e != nil {
			return errors.New("MCP config encode failed")
		}
		b = append(append(append([]byte{}, d.original...), '\n'), block...)
		var check map[string]any
		if toml.Unmarshal(b, &check) != nil {
			b, err = toml.Marshal(d.data)
		}
	} else {
		b, err = json.MarshalIndent(d.data, "", "  ")
	}
	if err != nil {
		return errors.New("MCP config encode failed")
	}
	if err = os.MkdirAll(filepath.Dir(d.path), 0700); err != nil {
		return errors.New("MCP directory unavailable")
	}
	f, err := os.CreateTemp(filepath.Dir(d.path), ".nexus-mcp-*")
	if err != nil {
		return errors.New("MCP config write failed")
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return errors.New("MCP config write failed")
	}
	if err = f.Close(); err != nil {
		return errors.New("MCP config write failed")
	}
	// Recheck after the network request; do not overwrite concurrent edits.
	current, err := read(d.path, d.toml)
	if err != nil {
		return err
	}
	if !bytes.Equal(current.original, d.original) {
		return errors.New("MCP config changed during setup; skipped")
	}
	if err = os.Rename(f.Name(), d.path); err != nil {
		return errors.New("MCP config write failed")
	}
	return nil
}

func Fetch(ctx context.Context, base, token string) (*protocol.NexusMCPConfig, error) {
	return request(ctx, base, token, http.MethodPost)
}

// Environment reads the bound platform's endpoint without issuing credentials.
func Environment(ctx context.Context, base, token string) (*protocol.NexusMCPConfig, error) {
	return request(ctx, base, token, http.MethodGet)
}

func request(ctx context.Context, base, token, method string) (*protocol.NexusMCPConfig, error) {
	endpoint, err := url.Parse(base)
	if err != nil {
		return nil, errors.New("invalid backend URL")
	}
	endpoint.Path = "/internal/v1/local-gateways/nexus-config"
	endpoint.RawPath = ""
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	req, err := http.NewRequestWithContext(ctx, method, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("invalid backend URL")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Nexus MCP request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Nexus MCP HTTP %d", res.StatusCode)
	}
	var config protocol.NexusMCPConfig
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&config) != nil {
		return nil, errors.New("invalid Nexus MCP response")
	}
	return &config, config.Validate()
}
