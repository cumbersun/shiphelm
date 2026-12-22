package console

import (
	"net"
	"net/url"
	"strings"
)

const (
	testOrigin       = "https://gate-codriver-test.gatexsecurity.com"
	preOrigin        = "https://gate-codriver-pre.gatexsecurity.com"
	productionOrigin = "https://gate-codriver.gatexsecurity.com"
	localOrigin      = "http://localhost:5181"
	loopbackOrigin   = "http://127.0.0.1:5181"
)

// AllowedOrigins uses fixed trusted sites, never the incoming Host or forwarding headers.
// All three deployed sites are trusted across environments. Configuration is additive.
func AllowedOrigins(mode string, additional []string) []string {
	origins := []string{testOrigin, preOrigin, productionOrigin}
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
