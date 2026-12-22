package provider

import (
	"encoding/json"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"os"
	"strconv"
	"strings"
)

func codexWorkflowConfig(config *protocol.WorkflowMCPConfig) (string, []string) {
	headers, env := []string{}, []string{}
	for i, key := range nexusHeaderKeys((*protocol.NexusMCPConfig)(config)) {
		name := "CODRIVER_WORKFLOW_HEADER_" + strconv.Itoa(i)
		headers = append(headers, strconv.Quote(key)+" = "+strconv.Quote(name))
		env = append(env, name+"="+config.Headers[key])
	}
	return "mcp_servers.workflow = { url = " + strconv.Quote(config.URL) + ", enabled = true, env_http_headers = { " + strings.Join(headers, ", ") + " } }", env
}
func claudeWorkflowFile(source string, config *protocol.WorkflowMCPConfig) (string, error) {
	data := struct {
		Servers map[string]any `json:"mcpServers"`
	}{Servers: map[string]any{}}
	if source != "" {
		raw, err := os.ReadFile(source)
		if err != nil {
			return "", err
		}
		if err = json.Unmarshal(raw, &data); err != nil {
			return "", err
		}
	}
	if data.Servers == nil {
		data.Servers = map[string]any{}
	}
	data.Servers["workflow"] = map[string]any{"type": "http", "url": config.URL, "headers": config.Headers}
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "codriver-workflow-*.json")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(raw); err != nil {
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
