//go:build livecatalog

package agentmcpcatalog

import (
	"context"
	"os"
	"testing"
)

// 手工验证用：go test -tags livecatalog -run TestLiveCatalog ./internal/pkg/agentmcpcatalog/
func TestLiveCatalog(t *testing.T) {
	base := os.Getenv("LIVE_CATALOG_BASE_URL")
	if base == "" {
		t.Skip("LIVE_CATALOG_BASE_URL not set")
	}
	tools, err := New(base).Load(context.Background())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	t.Logf("total=%d", len(tools))
	for _, tool := range tools[:3] {
		t.Logf("%s kind=%s confirm=%v inputs=%d", tool.Name, tool.Kind, tool.RequiresConfirmation, len(tool.Inputs))
		for _, in := range tool.Inputs {
			t.Logf("    - %s type=%s required=%v desc=%.40s", in.Name, in.Type, in.Required, in.Description)
		}
	}
}
