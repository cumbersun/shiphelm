package logic

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"

	"github.com/zeromicro/go-zero/core/conf"
)

func TestLarkTokenFromYAMLReachesLimenWithoutWebFallback(t *testing.T) {
	for _, tt := range []struct{ name, token, want string }{
		{"dedicated token", "  lark-only-token  ", "lark-only-token"},
		{"empty token", "", ""},
		{"whitespace token", "   ", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.Header.Get("X-Limen-Codrive-Token") != tt.want {
					t.Error("Lark request did not use its dedicated token")
				}
				if r.Header.Get("X-Limen-Token") != "sk-limen-yaml" {
					t.Error("Lark request did not carry Nacos Limen.Token as X-Limen-Token")
				}
				if r.Header.Get("Cookie") != "" || r.Header.Get("X-Gate-User-Id") != "user-local" {
					t.Error("Lark request identity changed")
				}
				if r.URL.Path == "/limen/api/v1/threads" {
					fmt.Fprint(w, `{"thread_id":"test-thread"}`)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
			}))
			defer upstream.Close()
			var loaded struct{ Limen config.LimenConf }
			yaml := fmt.Sprintf("Limen:\n  BaseURL: %q\n  AssistantID: test-assistant\n  Token: sk-limen-yaml\n  DebugToken: web-only-token\n  LarkDebugToken: %q\n", upstream.URL, tt.token)
			if err := conf.LoadFromYamlBytes([]byte(yaml), &loaded); err != nil {
				t.Fatal(err)
			}
			runtime := buildLarkAbeeRuntimeConfig(config.Config{Limen: loaded.Limen})
			client, err := larkabee.NewServerClient(runtime.Limen, upstream.Client())
			if err != nil {
				t.Fatal(err)
			}
			reply, err := client.Ask(context.Background(), larkabee.AskInput{UserID: "user-local", Prompt: "query"})
			if err != nil || reply != "ok" || calls != 2 {
				t.Fatalf("Ask: reply=%q err=%v calls=%d", reply, err, calls)
			}
			if loaded.Limen.DebugToken != "web-only-token" {
				t.Fatal("Web token was modified")
			}
		})
	}
}

func TestBuildLarkAbeeRuntimeConfigUsesBackendAndLimenSettings(t *testing.T) {
	got := buildLarkAbeeRuntimeConfig(config.Config{
		LarkAbee: config.LarkAbeeConf{
			Enabled:      true,
			OpenBaseURL:  "https://open.larksuite.com",
			BoardBaseURL: "https://codrive-pre.example.com",
			AppID:        "cli_local",
			AppSecret:    "secret-local",
			SpaceID:      "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
			SpaceName:    "本地空间",
		},
		Limen: config.LimenConf{
			BaseURL:        "https://limen.example",
			AssistantID:    "assistant-local",
			ModelName:      "model-local",
			ExpertKey:      "codrive_abee",
			Token:          "sk-limen-abee",
			DebugToken:     "web-debug-token",
			LarkDebugToken: "lark-token",
		},
	})

	if !got.Enabled || got.AppID != "cli_local" || got.AppSecret != "secret-local" {
		t.Fatalf("unexpected Lark runtime config: %+v", got)
	}
	if got.BoardBaseURL != "https://codrive-pre.example.com" {
		t.Fatalf("LarkAbee.BoardBaseURL did not reach runtime: %q", got.BoardBaseURL)
	}
	if got.Limen.BaseURL != "https://limen.example" || got.Limen.AssistantID != "assistant-local" {
		t.Fatalf("unexpected Limen runtime config: %+v", got.Limen)
	}
	if got.Limen.ModelName != "model-local" || got.Limen.ExpertKey != "codrive_abee" {
		t.Fatalf("unexpected model runtime config: %+v", got.Limen)
	}
	if got.Limen.AccessToken != "lark-token" {
		t.Fatalf("unexpected Limen passthrough config: %+v", got.Limen)
	}
	if got.Limen.LimenToken != "sk-limen-abee" {
		t.Fatalf("Limen.Token must reach the Lark server client as X-Limen-Token source: %+v", got.Limen)
	}
	if got.Limen.SpaceID != "6c6c376f-d0c1-49e3-a708-64c7b11f43fc" || got.SpaceName != "本地空间" {
		t.Fatalf("unexpected scope runtime config: %+v", got)
	}
}

func TestBuildLarkAbeeRuntimeConfigUsesLoadedConfigInsteadOfProcessOverrides(t *testing.T) {
	t.Setenv("LARK_APP_ID", "cli_env")
	t.Setenv("LARK_APP_SECRET", "secret-env")
	t.Setenv("LIMEN_DEBUG_TOKEN", "token-env")
	t.Setenv("LIMEN_LARK_DEBUG_TOKEN", "lark-token-env")
	t.Setenv("ABEE_ASSISTANT_ID", "assistant-env")
	t.Setenv("ABEE_MODEL_NAME", "model-env")
	t.Setenv("ABEE_EXPERT_KEY", "expert-env")
	t.Setenv("ABEE_SPACE_ID", "6c6c376f-d0c1-49e3-a708-64c7b11f43fc")
	t.Setenv("ABEE_SPACE_NAME", "环境空间")

	got := buildLarkAbeeRuntimeConfig(config.Config{
		Auth: config.AuthConfig{DisableMiddleware: true, HookUserId: "user-local"},
		LarkAbee: config.LarkAbeeConf{
			Enabled:   true,
			AppID:     "cli_file",
			AppSecret: "secret-file",
		},
		Limen: config.LimenConf{
			BaseURL:        "https://limen.example",
			AssistantID:    "assistant-file",
			DebugToken:     "web-token-file",
			LarkDebugToken: "lark-token-file",
		},
	})

	if got.AppID != "cli_file" || got.AppSecret != "secret-file" {
		t.Fatalf("runtime did not use loaded Lark config: %+v", got)
	}
	if got.Limen.AccessToken != "lark-token-file" || got.Limen.AssistantID != "assistant-file" {
		t.Fatalf("runtime did not use loaded Limen config: %+v", got.Limen)
	}
	if got.Limen.ModelName != "" || got.Limen.ExpertKey != "" {
		t.Fatalf("runtime unexpectedly used process Abee overrides: %+v", got.Limen)
	}
	if got.Limen.SpaceID != "" || got.SpaceName != "" {
		t.Fatalf("runtime unexpectedly used process scope overrides: %+v", got)
	}
}
