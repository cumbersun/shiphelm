package protocol

import "testing"

func TestWorkflowTransportDoesNotRelaxNexusPolicy(t *testing.T) {
	for _, address := range []string{"http://backend.test/mcp", "https://backend.test/mcp", "http://127.0.0.1:9580/mcp"} {
		if err := (&WorkflowMCPConfig{URL: address}).Validate(); err != nil {
			t.Fatal(address, err)
		}
	}
	if (&NexusMCPConfig{URL: "http://backend.test/mcp"}).Validate() == nil {
		t.Fatal("Nexus accepted remote HTTP")
	}
	for _, address := range []string{"", "file:///tmp/mcp", "ftp://backend.test/mcp", "https://user:secret@backend.test/mcp", "http://backend.test/mcp#fragment", "http://backend.test:invalid/mcp"} {
		if (&WorkflowMCPConfig{URL: address}).Validate() == nil {
			t.Fatal("accepted unsafe URL", address)
		}
	}
	for _, headers := range []map[string]string{{"Host": "other.test"}, {"Authorization": "secret\nInjected: true"}, {"Bad Header": "value"}} {
		if (&WorkflowMCPConfig{URL: "http://backend.test/mcp", Headers: headers}).Validate() == nil {
			t.Fatal("accepted unsafe headers")
		}
	}
}
