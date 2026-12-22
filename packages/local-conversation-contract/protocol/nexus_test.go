package protocol

import (
	"encoding/json"
	"testing"
)

func TestNexusConfigRejectsUnsafeAndMalformedConnections(t *testing.T) {
	for _, url := range []string{"", "file:///tmp/config", "http://remote.example/mcp", "https://user:password@host/mcp"} {
		if (&NexusMCPConfig{URL: url}).Validate() == nil {
			t.Fatal("accepted unsafe URL", url)
		}
	}
	for _, url := range []string{"https://nexus.example/mcp", "http://127.0.0.1:9999/mcp"} {
		if err := (&NexusMCPConfig{URL: url, Headers: map[string]string{"Authorization": "Bearer fixture"}}).Validate(); err != nil {
			t.Fatal(err)
		}
	}
	if (&NexusMCPConfig{URL: "https://nexus.example/mcp", Headers: map[string]string{"Authorization": "secret\nInjected: yes"}}).Validate() == nil {
		t.Fatal("accepted invalid header")
	}
}

func TestNexusExplicitDisabledWireConfig(t *testing.T) {
	var c NexusMCPConfig
	if err := json.Unmarshal([]byte(`{"enabled":false}`), &c); err != nil {
		t.Fatal(err)
	}
	if err := c.Validate(); err != nil {
		t.Fatalf("explicit disabled response rejected: %v", err)
	}
}
