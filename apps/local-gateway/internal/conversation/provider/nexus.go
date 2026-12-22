package provider

import (
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

func nexusHeaderKeys(config *protocol.NexusMCPConfig) []string {
	keys := make([]string, 0, len(config.Headers))
	for key := range config.Headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Only environment variable names enter argv. Values are scoped to the child.
func codexNexusConfig(config *protocol.NexusMCPConfig) (string, []string) {
	headers := []string{}
	env := []string{}
	for i, key := range nexusHeaderKeys(config) {
		name := "CODRIVER_NEXUS_HEADER_" + strconv.Itoa(i)
		headers = append(headers, strconv.Quote(key)+" = "+strconv.Quote(name))
		env = append(env, name+"="+config.Headers[key])
	}
	return "mcp_servers = { nexus = { url = " + strconv.Quote(config.URL) + ", enabled = true, env_http_headers = { " + strings.Join(headers, ", ") + " } } }", env
}

func cursorNexusServers(config *protocol.NexusMCPConfig) []any {
	headers := []any{}
	for _, key := range nexusHeaderKeys(config) {
		headers = append(headers, map[string]string{"name": key, "value": config.Headers[key]})
	}
	return []any{map[string]any{"name": "nexus", "type": "http", "url": config.URL, "headers": headers}}
}

func claudeNexusFile(config *protocol.NexusMCPConfig) (string, error) {
	data, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"nexus": map[string]any{"type": "http", "url": config.URL, "headers": config.Headers}}})
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "codriver-nexus-*.json")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		os.Remove(f.Name())
		return "", err
	}
	if err = f.Close(); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
