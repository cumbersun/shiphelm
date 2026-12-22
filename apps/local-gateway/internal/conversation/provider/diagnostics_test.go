package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviderDiagnosticRedaction(t *testing.T) {
	raw := "401 Unauthorized Authorization: Bearer secret-bearer\naccess_token=secret-token api_key=secret-key\nhttps://example.test/?key=secret-url\n{\"refresh_token\":\"secret-refresh\"}\n"
	got := sanitizeProviderDiagnostic(raw)
	for _, secret := range []string{"secret-bearer", "secret-token", "secret-key", "secret-url", "secret-refresh"} {
		if strings.Contains(got, secret) {
			t.Fatalf("credential leaked: %s", secret)
		}
	}
	if !strings.Contains(got, "401 Unauthorized") {
		t.Fatal("lost diagnostic")
	}
	if len(sanitizeProviderDiagnostic(strings.Repeat("a", 10000))) > 4200 {
		t.Fatal("unbounded diagnostic")
	}
}

func TestCodexStructuredFailureDetails(t *testing.T) {
	r := RunResult{}
	_, terminal, err := handleCodexNotification(context.Background(), &collectingSink{}, &processState{}, "error", map[string]any{"error": map[string]any{"message": "authentication failed token=secret-token", "additionalDetails": "HTTP 401 refresh token expired"}}, &r, new(string), new(string))
	if err != nil || !terminal || r.FailureCode != "provider_authentication_required" || strings.Contains(r.Err.Error(), "secret-token") || !strings.Contains(r.Err.Error(), "HTTP 401") {
		t.Fatalf("diagnostic: %+v %v", r, err)
	}
}

func TestCodexAuthConflictPreservesIndependentCredentials(t *testing.T) {
	source, home := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(source, "auth.json"), []byte("personal"), 0600)
	os.WriteFile(filepath.Join(home, "auth.json"), []byte("independent"), 0600)
	if err := refreshScopedCodexConfig(home, source); err == nil {
		t.Fatal("credential conflict must be explicit")
	}
	data, _ := os.ReadFile(filepath.Join(home, "auth.json"))
	if string(data) != "independent" {
		t.Fatal("overwrote independent credentials")
	}
}

func TestCodexStderrAuthenticationFailure(t *testing.T) {
	a := newCodexAdapter(codexHelperFactory("auth-crash"))
	h, err := a.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir()}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	if r.Err == nil || r.FailureCode != "provider_authentication_required" || !strings.Contains(r.Err.Error(), "退出码 23") || strings.Contains(r.Err.Error(), "private-do-not-display") {
		t.Fatalf("unsafe or missing stderr diagnostic: %+v", r)
	}
}

func TestScopedCodexRunReadsLoginCreatedAfterStartup(t *testing.T) {
	source, root := t.TempDir(), filepath.Join(t.TempDir(), "managed")
	home, err := prepareScopedCodexHome(root, source, "b", "u", "g")
	if err != nil {
		t.Fatal(err)
	}
	a := &scopedCodexAdapter{home: home, source: source, codexAdapter: newCodexAdapter(func(in RunInput) (Invocation, []string, error) {
		data, err := os.ReadFile(filepath.Join(in.CodexHome, "auth.json"))
		if err != nil || string(data) != "new-login-fixture" {
			t.Error("next run did not receive new login", err)
		}
		return codexHelperFactory("success")(in)
	})}
	os.WriteFile(filepath.Join(source, "auth.json"), []byte("new-login-fixture"), 0600)
	h, err := a.Start(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), ConversationID: "late-login"}, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	if r := <-h.Done; r.Err != nil || !r.CompletionConfirmed {
		t.Fatalf("late login run failed: %+v", r)
	}
}

func TestCodexLateLoginConcurrentConversations(t *testing.T) {
	source, home := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "auth.json"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() { <-start; results <- syncScopedCodexAuth(home, source) }()
	}
	close(start)
	for i := 0; i < 16; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}
