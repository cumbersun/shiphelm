package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProviderFailureHelper(t *testing.T) {
	if os.Getenv("PROVIDER_FAILURE_HELPER") != "1" {
		return
	}
	s := bufio.NewScanner(os.Stdin)
	for s.Scan() {
		var m map[string]any
		_ = json.Unmarshal(s.Bytes(), &m)
		r := map[string]any{}
		switch m["method"] {
		case "initialize":
			r["protocolVersion"] = 1
			r["agentCapabilities"] = map[string]any{"loadSession": true}
		case "session/new", "session/load":
			r["sessionId"] = "audit-session"
		case "session/prompt":
			b, _ := json.Marshal(map[string]any{"id": m["id"], "error": map[string]any{"code": -32000, "message": "You've hit your usage limit"}})
			fmt.Println(string(b))
			continue
		default:
			continue
		}
		b, _ := json.Marshal(map[string]any{"id": m["id"], "result": r})
		fmt.Println(string(b))
	}
	os.Exit(0)
}
func TestProviderFailureCursorQuota(t *testing.T) {
	a := newCursorAdapter(func(RunInput) (Invocation, []string, error) {
		return Invocation{Binary: os.Args[0], Args: []string{"-test.run=^TestProviderFailureHelper$"}}, []string{"PROVIDER_FAILURE_HELPER=1"}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h, err := a.Start(ctx, RunInput{Provider: Cursor, Workspace: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := <-h.Done
	t.Logf("quota result: code=%q error=%v", r.FailureCode, r.Err)
	if r.FailureCode != "provider_quota_exhausted" || r.Err == nil || !strings.Contains(r.Err.Error(), "usage limit") {
		t.Fatal("Cursor quota diagnostic lost")
	}
}
func TestProviderFailureLateCodexLogin(t *testing.T) {
	source, root := t.TempDir(), filepath.Join(t.TempDir(), "managed")
	home, err := prepareScopedCodexHome(root, source, "backend", "user", "gateway")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(source, "auth.json"), []byte(`{"fixture":"new-login"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = refreshScopedCodexConfig(home, source); err != nil {
		t.Fatal(err)
	}
	if _, err = os.ReadFile(filepath.Join(home, "auth.json")); err != nil {
		t.Fatalf("new login is not visible to existing adapter: %v", err)
	}
}
func TestProviderFailureExistingCodexLoginRefresh(t *testing.T) {
	source, root := t.TempDir(), filepath.Join(t.TempDir(), "managed")
	os.WriteFile(filepath.Join(source, "auth.json"), []byte("old-fixture"), 0600)
	home, err := prepareScopedCodexHome(root, source, "backend", "user", "gateway")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(source, "auth.json"), []byte("new-fixture"), 0600)
	b, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil || string(b) != "new-fixture" {
		t.Fatal("login update not shared", err)
	}
}
func TestProviderFailureFailureThenRecovery(t *testing.T) {
	for _, name := range []Name{Cursor, Codex} {
		t.Run(string(name), func(t *testing.T) {
			recovered := false
			factory := func(in RunInput) (Invocation, []string, error) {
				if name == Cursor {
					scenario := "auth-crash"
					if recovered {
						scenario = "material"
					}
					return cursorTestAdapter(scenario).factory(in)
				}
				scenario := "exit-before-complete"
				if recovered {
					scenario = "resume"
				}
				return codexHelperFactory(scenario)(in)
			}
			var a ProviderAdapter
			if name == Cursor {
				a = newCursorAdapter(factory)
			} else {
				a = newCodexAdapter(factory)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			in := RunInput{Provider: name, Workspace: t.TempDir(), Prompt: "test", ConversationID: "same"}
			h, err := a.Start(ctx, in, &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			r := <-h.Done
			if r.Err == nil {
				t.Fatal("expected first run failure")
			}
			recovered = true
			h, err = a.Resume(ctx, in, r.ProviderSessionID, &collectingSink{})
			if err != nil {
				t.Fatal(err)
			}
			r = <-h.Done
			if r.Err != nil || !r.CompletionConfirmed {
				t.Fatalf("same adapter did not recover: %+v", r)
			}
		})
	}
}
