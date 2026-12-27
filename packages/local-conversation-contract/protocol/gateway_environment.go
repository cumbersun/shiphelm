package protocol

import (
	"net/url"
	"strings"
)

// GatewayEnvironment is deployment-controlled and never derived from a request.
type GatewayEnvironment struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	BackendURL string   `json:"backend_url"`
	Origins    []string `json:"origins"`
}

// ValidGatewayEnvironments rejects ambiguous or invalid trust mappings as a whole.
func ValidGatewayEnvironments(envs []GatewayEnvironment) bool {
	ids, backends, origins := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, env := range envs {
		u, err := url.Parse(env.BackendURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(u.Host, "*") || strings.ContainsAny(env.BackendURL, "?#") || env.ID == "" || env.Name == "" || len(env.Origins) == 0 || ids[env.ID] || backends[env.BackendURL] {
			return false
		}
		ids[env.ID], backends[env.BackendURL] = true, true
		for _, origin := range env.Origins {
			o, err := url.Parse(origin)
			if err != nil || (o.Scheme != "http" && o.Scheme != "https") || o.Hostname() == "" || o.User != nil || o.Path != "" || o.RawQuery != "" || o.ForceQuery || o.Fragment != "" || strings.Contains(o.Host, "*") || strings.ContainsAny(origin, "?#") || origins[origin] {
				return false
			}
			origins[origin] = true
		}
	}
	return true
}

func GatewayEnvironmentForBackend(envs []GatewayEnvironment, backend string) (GatewayEnvironment, bool) {
	if !ValidGatewayEnvironments(envs) {
		return GatewayEnvironment{}, false
	}
	for _, env := range envs {
		if strings.TrimRight(backend, "/") == env.BackendURL {
			return env, true
		}
	}
	return GatewayEnvironment{}, false
}
func (e GatewayEnvironment) AllowsOrigin(origin string) bool {
	for _, allowed := range e.Origins {
		if origin == allowed {
			return true
		}
	}
	return false
}

// SameGatewayEnvironment compares the trusted mapping independently of origin order.
func SameGatewayEnvironment(a, b GatewayEnvironment) bool {
	if !ValidGatewayEnvironments([]GatewayEnvironment{a}) || !ValidGatewayEnvironments([]GatewayEnvironment{b}) || a.ID != b.ID || a.BackendURL != b.BackendURL || len(a.Origins) != len(b.Origins) {
		return false
	}
	for _, origin := range a.Origins {
		if !b.AllowsOrigin(origin) {
			return false
		}
	}
	return true
}
