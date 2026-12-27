package protocol

import "testing"

func TestGatewayEnvironmentTrust(t *testing.T) {
	envs := []GatewayEnvironment{{ID: "local", Name: "local", BackendURL: "http://127.0.0.1:9580", Origins: []string{"http://localhost:5173"}}}
	local, ok := GatewayEnvironmentForBackend(envs, "http://127.0.0.1:9580/")
	if !ok || !local.AllowsOrigin("http://localhost:5173") || local.AllowsOrigin("http://localhost:5173.evil") {
		t.Fatal(local)
	}
	for _, address := range []string{"https://evil.test", "http://127.0.0.1:9580@evil.test", "http://127.0.0.1:9580/path"} {
		if _, ok := GatewayEnvironmentForBackend(envs, address); ok {
			t.Fatal(address)
		}
	}
	for _, invalid := range []GatewayEnvironment{{ID: "x", Name: "x", BackendURL: "file://a", Origins: []string{"https://a.example"}}, {ID: "x", Name: "x", BackendURL: "https://a.example", Origins: []string{"https://*.example"}}} {
		if ValidGatewayEnvironments([]GatewayEnvironment{invalid}) {
			t.Fatal(invalid)
		}
	}
	if _, ok := GatewayEnvironmentForBackend(nil, "http://127.0.0.1:9580"); ok {
		t.Fatal("empty trusted")
	}
}
