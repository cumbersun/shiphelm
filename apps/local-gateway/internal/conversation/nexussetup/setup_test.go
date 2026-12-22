package nexussetup

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/packages/local-conversation-contract/protocol"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReusesExistingConfigWithoutIssuingCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(home, "codex"))
	t.Setenv("CURSOR_CONFIG_DIR", filepath.Join(home, "cursor"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	paths := Paths(home)
	original := []byte("# keep\n[mcp_servers.nexus]\nurl = 'https://nexus.example/mcp'\nenabled = false\n[mcp_servers.nexus.http_headers]\nAuthorization = 'Bearer existing'\n")
	os.MkdirAll(filepath.Dir(paths[0]), 0700)
	os.WriteFile(paths[0], original, 0600)
	fetch := func(context.Context) (*protocol.NexusMCPConfig, error) {
		t.Error("existing credentials must be reused without issuance")
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp", Headers: map[string]string{"Authorization": "Bearer new"}}, nil
	}
	for i := 0; i < 2; i++ {
		if err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, fetch); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(paths[0])
	if string(got) != string(original) {
		t.Fatal("matching Codex config changed")
	}
	for _, path := range paths[1:] {
		b, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(b), "Bearer existing") {
			t.Fatal("missing client did not inherit credentials")
		}
	}
}

func TestMalformedConfigNeverOverwritten(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	p := filepath.Join(home, "mcp.json")
	original := []byte("invalid secret fixture")
	os.WriteFile(p, original, 0600)
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, nil
	})
	if err == nil {
		t.Fatal("expected safe config error")
	}
	got, _ := os.ReadFile(p)
	if string(got) != string(original) {
		t.Fatal("invalid file overwritten")
	}
}

func TestWritesNativeConfigAndPreservesOtherSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	os.WriteFile(filepath.Join(home, "config.toml"), []byte("# keep comment\nmodel = 'test-model'\n[mcp_servers.other]\ncommand = 'other'\n"), 0600)
	os.WriteFile(filepath.Join(home, "mcp.json"), []byte(`{"setting":9007199254740993,"mcpServers":{"other":{"command":"other"}}}`), 0600)
	if err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp", Headers: map[string]string{"Authorization": "Bearer fixture"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for i, p := range Paths(home) {
		d, err := read(p, i == 0)
		if err != nil || !d.present {
			t.Fatal("config not readable")
		}
		stat, _ := os.Stat(p)
		if stat.Mode().Perm() != 0600 {
			t.Fatal("credential file must be private")
		}
		key := "mcpServers"
		headerKey := "headers"
		if i == 0 {
			key = "mcp_servers"
			headerKey = "http_headers"
			if d.data["model"] != "test-model" {
				t.Fatal("model changed")
			}
		}
		entry := d.data[key].(map[string]any)["nexus"].(map[string]any)
		if entry[headerKey].(map[string]any)["Authorization"] != "Bearer fixture" {
			t.Fatal("credentials not mapped")
		}
		if i == 1 && fmt.Sprint(d.data["setting"]) != "9007199254740993" {
			t.Fatal("numeric setting changed")
		}
	}
}

func TestConfigCreatedDuringFetchIsNotOverwritten(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	original := []byte(`{"mcpServers":{"nexus":{"url":"https://manual.example/mcp"}}}`)
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		os.WriteFile(filepath.Join(home, "mcp.json"), original, 0600)
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "changed during setup") {
		t.Fatal("expected concurrent edit conflict")
	}
	got, _ := os.ReadFile(filepath.Join(home, "mcp.json"))
	if string(got) != string(original) {
		t.Fatal("concurrent config overwritten")
	}
}

func TestFetchFailureDoesNotWriteAnyConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) { return nil, fmt.Errorf("secret fixture") })
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("unsafe error")
	}
	for _, p := range Paths(home) {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("unexpected config")
		}
	}
}

func TestFetchUsesDeviceIdentityAndFixedEndpoint(t *testing.T) {
	for _, status := range []int{200, 401, 503} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != "/internal/v1/local-gateways/nexus-config" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer device-fixture" {
				t.Error("incorrect device request")
			}
			w.WriteHeader(status)
			if status == 200 {
				io.WriteString(w, `{"url":"https://test.example/mcp","headers":{"Authorization":"Bearer personal-fixture"}}`)
			} else {
				io.WriteString(w, "secret fixture")
			}
		}))
		cfg, err := Fetch(context.Background(), s.URL+"/old-api?ignored=1", "device-fixture")
		s.Close()
		if status == 200 {
			if err != nil || cfg.Headers["Authorization"] != "Bearer personal-fixture" {
				t.Fatal("response contract mismatch")
			}
		} else if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("unsafe error")
		}
	}
}

func TestClaudeProjectNexusAndDisabledChoiceRemainUnchanged(t *testing.T) {
	for _, original := range []string{`{"projects":{"/project":{"mcpServers":{"nexus":{"url":"https://manual.example/mcp"}}}}}`, `{"disabledMcpServers":["nexus"]}`} {
		path := filepath.Join(t.TempDir(), ".claude.json")
		os.WriteFile(path, []byte(original), 0600)
		d, err := read(path, false)
		if err != nil || !d.present {
			t.Fatal("user configuration was not recognized")
		}
	}
}

func TestOverwriteNexusAcrossProvidersAndPreserveOnFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	originals := []string{
		"model = 'keep'\n[mcp_servers.nexus]\nurl = 'https://old.example/mcp'\n[mcp_servers.other]\ncommand = 'keep'\n",
		`{"mcpServers":{"nexus":{"url":"https://old.example/mcp","headers":{"Authorization":"old"}},"other":{"command":"keep"}}}`,
		`{"mcpServers":{"nexus":{"url":"https://old.example/mcp"},"other":{"command":"keep"}},"projects":{"/p":{"mcpServers":{"nexus":{"url":"https://old.example/mcp"},"other":{"command":"keep"}}}},"disabledMcpServers":["other"]}`,
	}
	for i, p := range Paths(home) {
		os.WriteFile(p, []byte(originals[i]), 0600)
	}
	if Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://new.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) { return nil, fmt.Errorf("failed") }) == nil {
		t.Fatal("expected failure")
	}
	for i, p := range Paths(home) {
		b, _ := os.ReadFile(p)
		if string(b) != originals[i] {
			t.Fatal("failure modified config")
		}
	}
	if err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://new.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		return &protocol.NexusMCPConfig{URL: "https://new.example/mcp", Headers: map[string]string{"Authorization": "new"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for i, p := range Paths(home) {
		b, _ := os.ReadFile(p)
		if strings.Contains(string(b), "old.example") || !strings.Contains(string(b), "new.example") || !strings.Contains(string(b), "keep") {
			t.Fatalf("provider %d not refreshed correctly", i)
		}
		d, err := read(p, i == 0)
		if err != nil || !d.present {
			t.Fatal("invalid config after overwrite")
		}
	}
}

func TestReuseAcrossAgentsPreservesMatchingSettings(t *testing.T) {
	for _, donor := range []int{0, 1, 2} {
		t.Run(fmt.Sprint(donor), func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("CODEX_HOME", home)
			t.Setenv("CURSOR_CONFIG_DIR", home)
			t.Setenv("CLAUDE_CONFIG_DIR", home)
			t.Setenv("NEXUS_TEST_AUTH", "Bearer reused")
			originals := []string{
				"# preserve\n[mcp_servers.nexus]\nurl = 'https://nexus.example/mcp'\nenabled = false\n[mcp_servers.nexus.env_http_headers]\nAuthorization = 'NEXUS_TEST_AUTH'\n",
				`{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"Bearer reused"},"disabled":true}}}`,
				`{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"Bearer reused"}}},"disabledMcpServers":["nexus"]}`,
			}
			paths := Paths(home)
			os.WriteFile(paths[donor], []byte(originals[donor]), 0600)
			err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
				t.Fatal("must not issue credentials")
				return nil, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(paths[donor])
			if string(b) != originals[donor] {
				t.Fatal("donor changed")
			}
			for i, p := range paths {
				if i != donor {
					b, _ := os.ReadFile(p)
					if !strings.Contains(string(b), "Bearer reused") {
						t.Fatal("credentials not copied")
					}
				}
			}
		})
	}
}

func TestMatchingClientsKeepTheirOwnCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	originals := []string{
		"[mcp_servers.nexus]\nurl = 'https://nexus.example/mcp'\n",
		`{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"cursor-own"}}}}`,
		`{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"claude-own"}}}}`,
	}
	for i, p := range Paths(home) {
		os.WriteFile(p, []byte(originals[i]), 0600)
	}
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) { t.Fatal("must not issue"); return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range Paths(home) {
		b, _ := os.ReadFile(p)
		if string(b) != originals[i] {
			t.Fatal("matching entry changed")
		}
	}
}

func TestEnvironmentUsesReadOnlyAuthenticatedRequest(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/internal/v1/local-gateways/nexus-config" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer device-fixture" {
			t.Error("invalid metadata request")
		}
		io.WriteString(w, `{"url":"https://nexus.example/mcp"}`)
	}))
	defer s.Close()
	c, err := Environment(context.Background(), s.URL+"/other?ignored=1", "device-fixture")
	if err != nil || c.URL != "https://nexus.example/mcp" || len(c.Headers) != 0 {
		t.Fatal("invalid metadata response")
	}
}

func TestDisabledEnvironmentDoesNotIssueOrWrite(t *testing.T) {
	disabled := false
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	if err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{Enabled: &disabled}, func(context.Context) (*protocol.NexusMCPConfig, error) { t.Fatal("must not issue"); return nil, nil }); err != nil {
		t.Fatal(err)
	}
	for _, p := range Paths(home) {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("unexpected write")
		}
	}
}

func TestMatchingClaudeProjectEntrySurvivesGlobalSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"projects":{"/p":{"mcpServers":{"nexus":{"url":"https://nexus.example/mcp","headers":{"Authorization":"project-own"}}}}}}`), 0600)
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		return &protocol.NexusMCPConfig{URL: "https://nexus.example/mcp", Headers: map[string]string{"Authorization": "global"}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(home, ".claude.json"))
	if !strings.Contains(string(b), "project-own") {
		t.Fatal("same-URL project credentials were replaced")
	}
}

func TestFetchedEndpointMustMatchEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	err := Ensure(context.Background(), home, &protocol.NexusMCPConfig{URL: "https://test.example/mcp"}, func(context.Context) (*protocol.NexusMCPConfig, error) {
		return &protocol.NexusMCPConfig{URL: "https://prod.example/mcp", Headers: map[string]string{"Authorization": "fixture"}}, nil
	})
	if err == nil {
		t.Fatal("wrong environment accepted")
	}
	for _, p := range Paths(home) {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatal("wrong environment written")
		}
	}
}

func TestStartupContractIssuesOnceThenReusesAcrossEnvironmentSwitch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("CURSOR_CONFIG_DIR", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	currentURL := "https://prod.example/mcp"
	issues := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer device" {
			t.Error("missing device identity")
		}
		response := protocol.NexusMCPConfig{URL: currentURL}
		if r.Method == http.MethodPost {
			issues++
			response.Headers = map[string]string{"Authorization": fmt.Sprintf("Bearer fixture-%d", issues)}
		}
		json.NewEncoder(w).Encode(response)
	}))
	defer s.Close()
	sync := func() {
		target, err := Environment(context.Background(), s.URL, "device")
		if err != nil {
			t.Fatal(err)
		}
		err = Ensure(context.Background(), home, target, func(ctx context.Context) (*protocol.NexusMCPConfig, error) { return Fetch(ctx, s.URL, "device") })
		if err != nil {
			t.Fatal(err)
		}
	}
	sync()
	// An agent loses its config: the next upgrade fills it from another agent.
	os.Remove(Paths(home)[1])
	sync()
	if issues != 1 {
		t.Fatal("same environment reissued credentials")
	}
	currentURL = "https://test.example/mcp"
	sync()
	sync()
	if issues != 2 {
		t.Fatal("new environment must issue exactly once")
	}
	for i, path := range Paths(home) {
		d, err := read(path, i == 0)
		if err != nil {
			t.Fatal(err)
		}
		entry := d.nexusEntry()
		c := d.credentials(entry)
		if c == nil || c.URL != "https://test.example/mcp" || c.Headers["Authorization"] != "Bearer fixture-2" {
			t.Fatal("environment switch not synchronized")
		}
	}
}
