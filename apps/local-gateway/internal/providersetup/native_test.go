package providersetup

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func nativeFixture(t *testing.T, name string, runner CommandRunner) *NativeDriver {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0700); err != nil {
		t.Fatal(err)
	}
	return NewNativeDriver(NativeConfig{Provider: name, Run: runner, ResolveExisting: func(context.Context) (string, error) { return path, nil }})
}

func TestNativeCursorExitZeroDoesNotMeanAuthenticated(t *testing.T) {
	d := nativeFixture(t, "cursor", func(_ context.Context, c NativeCommand) (int, error) {
		if strings.Join(c.Args, " ") != "--disable-auto-update status --format json" {
			t.Error("status must use native JSON")
		}
		c.OnLine(`{"status":"unauthenticated","isAuthenticated":false,"hasAccessToken":false,"hasRefreshToken":false}`, io.Discard)
		return 0, nil
	})
	a, err := d.Check(context.Background(), Runtime{BinaryPath: "/cli", Version: "2026.11.11-043ef28"})
	if err != nil || a.State != "login_required" || a.Scope != "shared" {
		t.Fatalf("auth=%+v err=%v", a, err)
	}
}

func TestNativeCursorParsesAuthenticatedJSONWithoutExposingAccount(t *testing.T) {
	d := nativeFixture(t, "cursor", func(_ context.Context, c NativeCommand) (int, error) {
		c.OnLine(`{"status":"authenticated","isAuthenticated":true,"hasAccessToken":true,"hasRefreshToken":true,"userInfo":{"email":"private@example.com"}}`, io.Discard)
		return 0, nil
	})
	a, err := d.Check(context.Background(), Runtime{BinaryPath: "/cli"})
	if err != nil || a.State != "authenticated" {
		t.Fatalf("auth=%+v err=%v", a, err)
	}
}

func TestNativeCursorUnavailableAccountLookupDoesNotClaimReady(t *testing.T) {
	d := nativeFixture(t, "cursor", func(_ context.Context, c NativeCommand) (int, error) {
		c.OnLine(`{"status":"authenticated","isAuthenticated":true,"hasAccessToken":true,"hasRefreshToken":true,"message":"Logged in (unable to fetch user details)"}`, io.Discard)
		return 0, nil
	})
	a, err := d.Check(context.Background(), Runtime{BinaryPath: "/cli"})
	if a.State != "unknown" || ErrorCode(err) != "auth_probe_failed" {
		t.Fatalf("unverified native auth result=%+v %v", a, err)
	}
}

func TestNativeCodexReadsAuthInTheExecutionScope(t *testing.T) {
	d := nativeFixture(t, "codex", func(_ context.Context, c NativeCommand) (int, error) {
		if !strings.Contains(strings.Join(c.Env, "\n"), "CODEX_HOME=/binding/codex") {
			t.Fatal("wrong login scope")
		}
		var sent bytes.Buffer
		c.OnLine(`{"id":1,"result":{}}`, &sent)
		if !strings.Contains(sent.String(), `"refreshToken":false`) {
			t.Fatal("checking reused auth must not refresh the personal credential store")
		}
		c.OnLine(`{"id":2,"result":{"account":null,"requiresOpenaiAuth":false}}`, io.Discard)
		return 0, nil
	})
	a, err := d.Check(context.Background(), Runtime{BinaryPath: "/cli", ConfigDir: "/binding/codex", AuthStrategy: "configured"})
	if err != nil || a.State != "not_required" {
		t.Fatalf("configured auth=%+v err=%v", a, err)
	}
}

func TestNativeClaudeRequiresValidStatusJSON(t *testing.T) {
	for _, test := range []struct {
		output, state string
		exit          int
		wantError     bool
	}{
		{`{"loggedIn":false,"authMethod":"none"}`, "login_required", 1, false},
		{`{"loggedIn":true,"authMethod":"claude.ai"}`, "authenticated", 0, false},
		{`network failed`, "unknown", 1, true},
	} {
		d := nativeFixture(t, "claude", func(_ context.Context, c NativeCommand) (int, error) {
			c.OnLine(test.output, io.Discard)
			return test.exit, nil
		})
		a, err := d.Check(context.Background(), Runtime{BinaryPath: "/cli"})
		if a.State != test.state || (err != nil) != test.wantError {
			t.Fatalf("output=%s auth=%+v err=%v", test.output, a, err)
		}
	}
}

func TestNativeLoginOnlyExposesOfficialAuthorizationURL(t *testing.T) {
	d := nativeFixture(t, "codex", func(_ context.Context, c NativeCommand) (int, error) {
		c.OnLine("raw-secret https://evil.example/auth?code=secret", io.Discard)
		c.OnLine("Open https://auth.openai.com/oauth/authorize?state=private", io.Discard)
		return 0, nil
	})
	var prompts []*AuthorizationPrompt
	err := d.Login(context.Background(), Runtime{BinaryPath: "/cli", AuthStrategy: "managed"}, func(_ string, p *AuthorizationPrompt) {
		if p != nil {
			prompts = append(prompts, p)
		}
	})
	if err != nil || len(prompts) != 1 || !strings.HasPrefix(prompts[0].URL, "https://auth.openai.com/") {
		t.Fatalf("prompts=%v err=%v", prompts, err)
	}
}

func TestNativeExplicitInvalidPathNeverFallsBack(t *testing.T) {
	t.Setenv("CODRIVER_CODEX_PATH", filepath.Join(t.TempDir(), "missing"))
	d := nativeFixture(t, "codex", func(context.Context, NativeCommand) (int, error) {
		t.Fatal("invalid configured path invoked CLI")
		return 0, nil
	})
	if _, err := d.Discover(context.Background(), Runtime{}); ErrorCode(err) != "configured_path_invalid" {
		t.Fatalf("configured path=%v", err)
	}
}
