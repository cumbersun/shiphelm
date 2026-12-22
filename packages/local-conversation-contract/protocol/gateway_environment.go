package protocol

import "strings"

// GatewayEnvironment is an explicit trust mapping. Never derive a backend from
// a browser-provided URL. Adding another environment requires reviewing this map.
type GatewayEnvironment struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	BackendURL string   `json:"backend_url"`
	Origins    []string `json:"origins"`
}

func GatewayEnvironments() []GatewayEnvironment {
	return []GatewayEnvironment{
		{ID: "local", Name: "本地环境", BackendURL: "http://127.0.0.1:9580", Origins: []string{"http://localhost:5173", "http://127.0.0.1:5173", "http://127.0.0.1:5713"}},
		{ID: "test", Name: "测试环境", BackendURL: "http://gate-aicp.test.halftrust.xyz", Origins: []string{"https://gate-codriver-test.gatexsecurity.com"}},
		{ID: "pre", Name: "预发环境", BackendURL: "http://gate-codriver-pre.fulltrust.link", Origins: []string{"https://gate-codriver-pre.gatexsecurity.com"}},
		{ID: "prod", Name: "生产环境", BackendURL: "http://gate-codriver.fulltrust.link", Origins: []string{"https://gate-codriver.gatexsecurity.com"}},
	}
}
func GatewayEnvironmentForBackend(backend string) (GatewayEnvironment, bool) {
	for _, env := range GatewayEnvironments() {
		if strings.TrimRight(strings.TrimSpace(backend), "/") == env.BackendURL {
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
