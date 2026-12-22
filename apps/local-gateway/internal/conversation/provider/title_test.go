package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexTitleUsesIsolatedEphemeralReadOnlyInvocation(t *testing.T) {
	title, err := generateCodexTitle(context.Background(), "请给代码面板增加 Git 信息", func(_ context.Context, dir string, args []string, prompt string) error {
		joined := strings.Join(args, " ")
		for _, part := range []string{"--ephemeral", "--ignore-user-config", "read-only", "features.shell_tool=false", "project_doc_max_bytes=0", "--output-schema"} {
			if !strings.Contains(joined, part) {
				t.Error("missing", part)
			}
		}
		if !strings.Contains(prompt, "请给代码面板增加 Git 信息") {
			t.Error("missing first message")
		}
		return os.WriteFile(filepath.Join(dir, "title.json"), []byte(`{"title":"新增 Git 信息栏"}`), 0600)
	})
	if err != nil || title != "新增 Git 信息栏" {
		t.Fatalf("%q %v", title, err)
	}
}
func TestCodexTitleRejectsBadOutputAndPropagatesFailure(t *testing.T) {
	for _, body := range []string{`{"title":""}`, `{"title":"a\nb"}`, `not json`, `{"title":"` + strings.Repeat("字", 33) + `"}`} {
		if _, err := generateCodexTitle(context.Background(), "test", func(_ context.Context, dir string, _ []string, _ string) error {
			return os.WriteFile(filepath.Join(dir, "title.json"), []byte(body), 0600)
		}); err == nil {
			t.Fatal("accepted", body)
		}
	}
	if _, err := generateCodexTitle(context.Background(), "test", func(context.Context, string, []string, string) error { return errors.New("offline") }); err == nil {
		t.Fatal("failure hidden")
	}
}

// Opt-in smoke test uses the installed, authenticated Codex and a synthetic prompt.
func TestCodexTitleInstalledCLI(t *testing.T) {
	if os.Getenv("CODRIVE_TITLE_SMOKE") != "1" {
		t.Skip("requires installed and logged-in Codex")
	}
	title, err := GenerateConversationTitle(context.Background(), "需求详情的任务执行页面，右侧代码改动面板底部新增固定区域，展示 Git 仓库、当前分支和工作区状态。")
	if err != nil {
		t.Fatal(err)
	}
	t.Log("generated title:", title)
}
