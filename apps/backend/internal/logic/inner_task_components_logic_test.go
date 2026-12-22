package logic

import (
	"reflect"
	"strings"
	"testing"
)

func TestNexusHTTPToMCPRemoteConfig(t *testing.T) {
	config := nexusHTTPToMCPRemoteConfig(map[string]any{
		"url": "https://nexus.example/mcp",
		"headers": map[string]any{
			"X-API-Key":     "key",
			"Authorization": "Bearer token",
		},
	})

	if got, want := config["command"], any("npx"); got != want {
		t.Fatalf("command = %v, want %v", got, want)
	}
	wantArgs := []any{
		"-y", "mcp-remote", "https://nexus.example/mcp",
		"--header", "Authorization:${NEXUS_MCP_AUTHORIZATION}",
		"--header", "x-api-key:${NEXUS_MCP_X_API_KEY}",
	}
	if got := config["args"]; !reflect.DeepEqual(got, wantArgs) {
		t.Fatalf("args = %#v, want %#v", got, wantArgs)
	}
	wantEnv := map[string]any{
		"NEXUS_MCP_AUTHORIZATION": "Bearer token",
		"NEXUS_MCP_X_API_KEY":     "key",
	}
	if got := config["env"]; !reflect.DeepEqual(got, wantEnv) {
		t.Fatalf("env = %#v, want %#v", got, wantEnv)
	}
	for _, field := range []string{"url", "transport", "headers"} {
		if _, found := config[field]; found {
			t.Fatalf("unexpected HTTP field %q in stdio config", field)
		}
	}
}

func TestNexusConfigForPlatformUsesHTTPExceptClaudeGUI(t *testing.T) {
	rawConfig := map[string]any{
		"url": "https://nexus.example/mcp",
		"headers": map[string]any{
			"Authorization": "Bearer token",
		},
	}

	for _, platform := range []string{"codex-cli", "codex-gui", "cursor", "claude-cli"} {
		config := nexusConfigForPlatform(rawConfig, platform)
		if got, want := config["transport"], any("streamable-http"); got != want {
			t.Fatalf("platform %q transport = %v, want %v", platform, got, want)
		}
		if _, found := config["command"]; found {
			t.Fatalf("platform %q unexpectedly received stdio config", platform)
		}
	}

	config := nexusConfigForPlatform(rawConfig, " Claude-GUI ")
	if got, want := config["command"], any("npx"); got != want {
		t.Fatalf("Claude GUI command = %v, want %v", got, want)
	}
	if _, found := config["transport"]; found {
		t.Fatal("Claude GUI unexpectedly received HTTP config")
	}
}

func TestNexusHTTPToMCPRemoteConfigRejectsMissingURL(t *testing.T) {
	if got := nexusHTTPToMCPRemoteConfig(map[string]any{"headers": map[string]any{}}); got != nil {
		t.Fatalf("config = %#v, want nil", got)
	}
}

func TestSelectPromptTemplateRejectsUnknownGatewayVersion(t *testing.T) {
	templates := []promptTemplateCandidate{
		{TemplateContent: "old", Version: "1.0.0"},
		{TemplateContent: "new", Version: "2.0.0"},
	}
	if _, ok := selectPromptTemplate(templates, "local-dev"); ok {
		t.Fatal("unknown gateway version must not fall back to an old prompt template")
	}
}

func TestSelectPromptTemplateUsesHighestCompatibleVersion(t *testing.T) {
	templates := []promptTemplateCandidate{
		{TemplateContent: "old", Version: "1.0.0"},
		{TemplateContent: "new", Version: "2.0.0"},
		{TemplateContent: "future", Version: "3.0.0"},
	}
	got, ok := selectPromptTemplate(templates, "2.5.0")
	if !ok {
		t.Fatal("expected a compatible template")
	}
	if got.TemplateContent != "new" {
		t.Fatalf("template = %q, want new", got.TemplateContent)
	}
}

func TestSelectPromptTemplateSeparatesLegacyAndMultiSkillGateways(t *testing.T) {
	templates := []promptTemplateCandidate{
		{TemplateContent: "legacy {{.SkillKey}} {{.SkillName}}", Version: "0.4.0"},
		{TemplateContent: "legacy-0.4.1 {{.SkillKey}} {{.SkillName}}", Version: "0.4.1"},
		{TemplateContent: "multi {{range .TaskSkills}}{{.SkillKey}}{{end}}", Version: "0.4.2"},
	}

	oldTemplate, ok := selectPromptTemplate(templates, "0.4.1")
	if !ok {
		t.Fatal("expected a template for gateway 0.4.1")
	}
	if strings.Contains(oldTemplate.TemplateContent, ".TaskSkills") {
		t.Fatal("gateway 0.4.1 must receive the legacy single-Skill template")
	}
	if oldTemplate.Version != "0.4.1" {
		t.Fatalf("gateway 0.4.1 selected template version %q", oldTemplate.Version)
	}

	newTemplate, ok := selectPromptTemplate(templates, "0.4.2")
	if !ok {
		t.Fatal("expected a template for gateway 0.4.2")
	}
	if !strings.Contains(newTemplate.TemplateContent, ".TaskSkills") {
		t.Fatal("gateway 0.4.2 must receive the multi-Skill template")
	}
}
