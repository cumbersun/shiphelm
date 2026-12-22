package nexus

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/zeromicro/go-zero/core/logx"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"gateai_aicp/packages/local-conversation-contract/protocol"
)

// FetchPersonalMCPConfig exchanges a short-lived user assertion for personal MCP
// credentials. Neither response bodies nor credentials are included in errors.
func FetchPersonalMCPConfig(ctx context.Context, client *http.Client, base, token string) (result *protocol.NexusMCPConfig, err error) {
	started := time.Now()
	status := 0
	// Only log our fixed error messages, never upstream bodies or transport errors.
	defer func() {
		if err != nil {
			host := ""
			if u, parseErr := url.Parse(base); parseErr == nil {
				host = u.Hostname()
			}
			logx.WithContext(ctx).Errorf("[nexus-mcp] stage=exchange upstream_host=%q upstream_status=%d duration_ms=%d reason=%s", host, status, time.Since(started).Milliseconds(), err.Error())
		}
	}()
	endpoint := strings.TrimRight(base, "/") + "/api/developer/api-credentials/mcp-config/signed-token"
	if err := (&protocol.NexusMCPConfig{URL: endpoint}).Validate(); err != nil {
		return nil, errors.New("Nexus endpoint unavailable")
	}
	body, _ := json.Marshal(map[string]string{"token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("Nexus request invalid")
	}
	req.Header.Set("Content-Type", "application/json")
	safeClient := *client
	safeClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := safeClient.Do(req)
	if err != nil {
		return nil, errors.New("Nexus MCP request failed")
	}
	defer res.Body.Close()
	status = res.StatusCode
	if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated {
		return nil, errors.New("Nexus MCP request rejected")
	}
	var root struct {
		Data    json.RawMessage            `json:"data"`
		Servers map[string]json.RawMessage `json:"mcpServers"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&root) != nil {
		return nil, errors.New("Nexus MCP response invalid")
	}
	if len(root.Data) > 0 {
		var data struct {
			Servers map[string]json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(root.Data, &data) != nil {
			return nil, errors.New("Nexus MCP response invalid")
		}
		root.Servers = data.Servers
	}
	var server struct {
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Auth    struct {
			Token  string `json:"token"`
			Bearer string `json:"bearer"`
		} `json:"auth"`
	}
	if json.Unmarshal(root.Servers["nexus"], &server) != nil {
		return nil, errors.New("Nexus MCP entry missing")
	}
	if server.Headers == nil {
		server.Headers = map[string]string{}
	}
	bearer := server.Auth.Token
	if bearer == "" {
		bearer = server.Auth.Bearer
	}
	if bearer != "" {
		for key := range server.Headers {
			if strings.EqualFold(key, "Authorization") {
				delete(server.Headers, key)
			}
		}
		server.Headers["Authorization"] = "Bearer " + bearer
	}
	cfg := &protocol.NexusMCPConfig{URL: server.URL, Headers: server.Headers}
	if cfg.Validate() != nil {
		return nil, errors.New("Nexus MCP configuration invalid")
	}
	return cfg, nil
}
