package console

import (
	"net"
	"net/url"
	"strings"
)

const (
	localOrigin    = "http://localhost:5181"
	loopbackOrigin = "http://127.0.0.1:5181"
)

// AllowedOrigins uses configured sites, never the incoming Host or forwarding headers.
func AllowedOrigins(mode string, additional []string) []string {
	origins := []string{}
	if mode == "dev" {
		origins = append(origins, localOrigin, loopbackOrigin)
	}
	for _, origin := range additional {
		// Local development origins must not become trusted on a deployed backend,
		// even when its configuration was copied from the local template.
		parsed, err := url.Parse(origin)
		if err != nil {
			continue
		}
		host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
		if mode != "dev" && (host == "localhost" || net.ParseIP(host).IsLoopback()) {
			continue
		}
		origins = append(origins, origin)
	}
	return origins
}
