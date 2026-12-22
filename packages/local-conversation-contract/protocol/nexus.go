package protocol

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// NexusMCPConfig is a credential-bearing HTTP response, never a Run/event payload.
type NexusMCPConfig struct {
	// Omitted by older backends. Only explicit false disables MCP provisioning.
	Enabled *bool             `json:"enabled,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (c *NexusMCPConfig) Validate() error {
	return c.validate(false)
}

func (c *NexusMCPConfig) validate(allowRemoteHTTP bool) error {
	if c == nil {
		return errors.New("Nexus 配置缺失")
	}
	if c.Enabled != nil && !*c.Enabled {
		if c.URL != "" || len(c.Headers) != 0 {
			return errors.New("已关闭的 Nexus 配置不能包含连接信息")
		}
		return nil
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
		return errors.New("Nexus 地址无效")
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "https" && !(u.Scheme == "http" && (allowRemoteHTTP || u.Hostname() == "localhost" || ip != nil && ip.IsLoopback())) {
		if allowRemoteHTTP {
			return errors.New("Nexus 连接必须使用 HTTP 或 HTTPS")
		}
		return errors.New("Nexus 远程连接必须使用 HTTPS")
	}
	if len(c.Headers) > 32 {
		return errors.New("Nexus 请求头过多")
	}
	for key, value := range c.Headers {
		if key == "" || len(value) > 16384 || strings.ContainsAny(value, "\r\n\x00") {
			return errors.New("Nexus 请求头无效")
		}
		for _, ch := range key {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", ch)) {
				return errors.New("Nexus 请求头名称无效")
			}
		}
		if http.CanonicalHeaderKey(key) == "Host" {
			return errors.New("Nexus 不允许覆盖 Host")
		}
	}
	return nil
}
