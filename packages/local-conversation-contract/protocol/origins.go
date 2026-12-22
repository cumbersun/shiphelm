package protocol

import (
	"fmt"
	"net"
	"net/url"
	"strings"
)

// NormalizeConversationOrigins enforces the same explicit-origin boundary as
// the Gateway browser endpoints. HTTP is allowed only for loopback development.
func NormalizeConversationOrigins(origins []string) ([]string, error) {
	result := []string{}
	seen := map[string]bool{}
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		u, err := url.Parse(origin)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(origin, "*,#\r\n") {
			return nil, fmt.Errorf("invalid conversation Origin %q", origin)
		}
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || ip != nil && ip.IsLoopback())) {
			return nil, fmt.Errorf("conversation Origin requires HTTPS or HTTP loopback: %q", origin)
		}
		if !seen[origin] {
			result = append(result, origin)
			seen[origin] = true
		}
	}
	return result, nil
}
