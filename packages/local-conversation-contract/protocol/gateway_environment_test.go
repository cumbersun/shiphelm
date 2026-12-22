package protocol

import "testing"

func TestGatewayEnvironmentTrust(t *testing.T) {
	local, ok := GatewayEnvironmentForBackend("http://127.0.0.1:9580/")
	if !ok || local.ID != "local" || !local.AllowsOrigin("http://localhost:5173") {
		t.Fatal(local)
	}
	test, ok := GatewayEnvironmentForBackend("http://gate-aicp.test.halftrust.xyz")
	if !ok || test.ID != "test" || test.AllowsOrigin("http://localhost:5173") {
		t.Fatal(test)
	}
	for _, address := range []string{"https://evil.test", "http://127.0.0.1:9580@evil.test", "http://127.0.0.1:9580/path"} {
		if _, ok := GatewayEnvironmentForBackend(address); ok {
			t.Fatal("trusted", address)
		}
	}
}
