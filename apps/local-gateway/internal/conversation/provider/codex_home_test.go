package provider

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScopedCodexHomeIsolation(t *testing.T) {
	base := t.TempDir()
	source := filepath.Join(base, "personal")
	if err := os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	config := "model = 'chosen'\nmodel_instructions_file = 'instructions.md'\nsqlite_home = '/personal-state'\n"
	os.WriteFile(filepath.Join(source, "config.toml"), []byte(config), 0600)
	os.WriteFile(filepath.Join(source, "instructions.md"), []byte("instructions"), 0600)
	os.WriteFile(filepath.Join(source, "auth.json"), []byte(`{"test":"not-a-token"}`), 0600)
	os.Mkdir(filepath.Join(source, "sessions"), 0700)
	root := filepath.Join(base, "managed")
	home, err := prepareScopedCodexHome(root, source, "platform-a", "user-a", "gateway-a")
	if err != nil {
		t.Fatal(err)
	}
	same, err := prepareScopedCodexHome(root, source, "platform-a", "user-a", "gateway-a")
	if err != nil || home != same {
		t.Fatal("scope not stable", err)
	}
	for _, scope := range [][3]string{{"platform-b", "user-a", "gateway-a"}, {"platform-a", "user-b", "gateway-a"}, {"platform-a", "user-a", "gateway-b"}} {
		other, err := prepareScopedCodexHome(root, source, scope[0], scope[1], scope[2])
		if err != nil || other == home {
			t.Fatal("scope collision", err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	if strings.Contains(string(data), "/personal-state") || !strings.Contains(string(data), filepath.Join(source, "instructions.md")) {
		t.Fatal("config isolation/relative path failed", string(data))
	}
	original, _ := os.ReadFile(filepath.Join(source, "config.toml"))
	if string(original) != config {
		t.Fatal("personal config changed")
	}
	auth, err := os.Readlink(filepath.Join(home, "auth.json"))
	if err != nil || auth != filepath.Join(source, "auth.json") {
		t.Fatal("login not shared", err)
	}
	if _, err := os.Lstat(filepath.Join(home, "sessions")); !os.IsNotExist(err) {
		t.Fatal("personal sessions imported")
	}
	info, _ := os.Stat(home)
	if info.Mode().Perm() != 0700 {
		t.Fatal("unsafe directory")
	}
}

func TestScopedCodexAdapterRejectsLegacyAndSerializes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "personal-home-must-not-reach-child")
	t.Setenv("CODEX_SQLITE_HOME", "personal-db-must-not-reach-child")
	t.Setenv("GO_CODEX_EXPECT_HOME", home)
	adapter := &scopedCodexAdapter{codexAdapter: newCodexAdapter(codexHelperFactory("success")), home: home}
	input := RunInput{Provider: Codex, ConversationID: "conversation", Workspace: t.TempDir(), Prompt: "hello"}
	if _, err := adapter.Resume(context.Background(), input, "legacy-thread", &collectingSink{}); err == nil {
		t.Fatal("legacy session accepted")
	}
	release, err := acquireCodexConversation(home, input.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.Start(context.Background(), input, &collectingSink{}); err == nil {
		t.Fatal("parallel writer accepted")
	}
	release()
	handle, err := adapter.Start(context.Background(), input, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	// A new adapter instance models Gateway restart; ownership must persist.
	adapter = &scopedCodexAdapter{codexAdapter: newCodexAdapter(codexHelperFactory("resume")), home: home}
	handle, err = adapter.Resume(context.Background(), input, result.ProviderSessionID, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result = <-handle.Done
	if result.Err != nil {
		t.Fatal(result.Err)
	}
	input.ConversationID = "other"
	if _, err := adapter.Resume(context.Background(), input, result.ProviderSessionID, &collectingSink{}); err == nil {
		t.Fatal("cross conversation resume accepted")
	}
}

func TestScopedCodexAdapterNeverRebuildsMissingHistory(t *testing.T) {
	home := t.TempDir()
	input := RunInput{Provider: Codex, ConversationID: "c", Workspace: t.TempDir(), Prompt: "hello"}
	adapter := &scopedCodexAdapter{codexAdapter: newCodexAdapter(codexHelperFactory("success")), home: home}
	handle, err := adapter.Start(context.Background(), input, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	adapter.codexAdapter = newCodexAdapter(codexHelperFactory("resume-rejected"))
	handle, err = adapter.Resume(context.Background(), input, result.ProviderSessionID, &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result = <-handle.Done
	if result.Err == nil || result.ResumeRejected {
		t.Fatal("missing isolated history must not silently rebuild", result)
	}
}

func TestScopedCodexHomeRejectsSymlink(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "root")
	os.Symlink(t.TempDir(), root)
	if _, err := prepareScopedCodexHome(root, t.TempDir(), "p", "u", "g"); err == nil {
		t.Fatal("symlinked root accepted")
	}
}

func TestCodexActiveWriterDoesNotRebuild(t *testing.T) {
	adapter := newCodexAdapter(codexHelperFactory("active-writer"))
	handle, err := adapter.Resume(context.Background(), RunInput{Provider: Codex, Workspace: t.TempDir(), Prompt: "hello"}, "busy-thread", &collectingSink{})
	if err != nil {
		t.Fatal(err)
	}
	result := <-handle.Done
	if result.Err == nil || !strings.Contains(result.Err.Error(), "其他客户端") || result.ResumeRejected {
		t.Fatal("active writer must fail clearly without rebuilding", result)
	}
}
