package main

import (
	"os"
	"path/filepath"
	"testing"

	"gateai_aicp/apps/backend/internal/config"

	lark "github.com/larksuite/oapi-sdk-go/v3"
)

func TestResolveLarkOpenBaseURL(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "default to Lark Global", want: lark.LarkBaseUrl},
		{name: "whitespace defaults to Lark Global", value: "  ", want: lark.LarkBaseUrl},
		{name: "explicit Feishu domain", value: "  " + lark.FeishuBaseUrl + "  ", want: lark.FeishuBaseUrl},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveLarkOpenBaseURL(tt.value); got != tt.want {
				t.Fatalf("resolveLarkOpenBaseURL(%q) = %q, want %q", tt.value, got, tt.want)
			}
		})
	}
}

func TestLoadLarkAbeeConfigFromYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "aicp-local.yaml")
	content := []byte(`LarkAbee:
  Enabled: true
  OpenBaseURL: "https://open.larksuite.com"
  AppID: "cli_from_file"
  AppSecret: "secret_from_file"
`)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := loadLarkAbeeConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || got.AppID != "cli_from_file" || got.AppSecret != "secret_from_file" {
		t.Fatalf("unexpected LarkAbee config: %+v", got)
	}
}

func TestResolveLarkAbeeConfigEnvironmentOverridesFile(t *testing.T) {
	t.Setenv("LARK_APP_ID", "cli_from_env")
	t.Setenv("LARK_APP_SECRET", "secret_from_env")
	t.Setenv("LARK_OPEN_BASE_URL", "https://open.feishu.cn")

	got := resolveLarkAbeeConfig(config.LarkAbeeConf{
		Enabled:     true,
		OpenBaseURL: lark.LarkBaseUrl,
		AppID:       "cli_from_file",
		AppSecret:   "secret_from_file",
	})

	if got.AppID != "cli_from_env" || got.AppSecret != "secret_from_env" || got.OpenBaseURL != lark.FeishuBaseUrl {
		t.Fatalf("environment did not override file config: %+v", got)
	}
}
