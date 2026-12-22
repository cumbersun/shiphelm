package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opt-in end-to-end check of the production adapter and installed CLI. Uses
// temporary runtime state, personal login/config read-only, and model tool
// metadata only; does not invoke Nexus business tools.
func TestCodexMCPRealDiscoveryStartAndResume(t *testing.T) {
	if os.Getenv("RUN_REAL_CODEX_MCP") != "1" {
		t.Skip("set RUN_REAL_CODEX_MCP=1 to test the installed CLI and authenticated Nexus")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	source := os.Getenv("CODEX_HOME")
	if source == "" {
		source = filepath.Join(home, ".codex")
	}
	runtime, err := os.MkdirTemp("/tmp", "cm-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(runtime)
	if err := refreshScopedCodexConfig(runtime, source); err != nil {
		t.Fatal(err)
	}
	adapter, err := NewAdapter(Codex)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	input := RunInput{Provider: Codex, CodexHome: runtime, Workspace: runtime,
		Prompt: "Use functions.exec to inspect ALL_TOOLS and count tools whose name contains nexus. Do not call any Nexus tools or read files. If the count is positive, reply exactly NEXUS_TOOLS_READY; otherwise reply NEXUS_TOOLS_MISSING. You must inspect the current tool list even if history contains a previous result."}
	session := ""
	for _, resume := range []bool{false, true} {
		var handle ProcessHandle
		if resume {
			handle, err = adapter.Resume(ctx, input, session, &collectingSink{})
		} else {
			handle, err = adapter.Start(ctx, input, &collectingSink{})
		}
		if err != nil {
			t.Fatal(err)
		}
		result := <-handle.Done
		if result.Err != nil || strings.TrimSpace(result.FinalText) != "NEXUS_TOOLS_READY" {
			t.Fatalf("resume=%v error=%v final=%q", resume, result.Err, result.FinalText)
		}
		session = result.ProviderSessionID
		t.Logf("resume=%v: %s", resume, result.FinalText)
	}
}
