package workflowexecution

import (
	"strings"
	"testing"
)

func TestGatewayDocumentValidation(t *testing.T) {
	f := GatewayDocument{BrowserDocument: BrowserDocument{ID: "11111111-1111-4111-8111-111111111111", Name: "plan.md", Size: 10, SHA256: strings.Repeat("a", 64)}, GatewayID: "22222222-2222-4222-8222-222222222222", WorkspaceRef: "file_11111111-1111-4111-8111-111111111111", Path: "/Users/user/docs/plan.md"}
	if e := validateGatewayDocument(f, "MARKDOWN"); e != nil {
		t.Fatal(e)
	}
	for _, p := range []string{"relative/plan.md", "/tmp/../plan.md", "/tmp/other.md", "/tmp/.ssh/plan.md"} {
		bad := f
		bad.Path = p
		if validateGatewayDocument(bad, "MARKDOWN") == nil {
			t.Fatal(p)
		}
	}
	if validateGatewayDocument(f, "HTML") == nil {
		t.Fatal("format mismatch")
	}
}
