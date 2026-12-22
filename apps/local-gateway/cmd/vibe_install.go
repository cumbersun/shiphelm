package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// vibe-install wires the gateway's vibe-hook into Claude Code by merging hook
// entries into ~/.claude/settings.json. Idempotent: re-running is a no-op.
// vibe-uninstall removes them.
var vibeInstallCmd = &cobra.Command{
	Use:   "vibe-install",
	Short: "把 Vibe Live hook 写入 ~/.claude/settings.json（监控本机 Claude Code 会话）",
	RunE:  func(_ *cobra.Command, _ []string) error { return mutateClaudeHooks(true) },
}

var vibeUninstallCmd = &cobra.Command{
	Use:   "vibe-uninstall",
	Short: "从 ~/.claude/settings.json 移除 Vibe Live hook",
	RunE:  func(_ *cobra.Command, _ []string) error { return mutateClaudeHooks(false) },
}

func init() {
	rootCmd.AddCommand(vibeInstallCmd)
	rootCmd.AddCommand(vibeUninstallCmd)
}

// hookEvents we register. PreToolUse is the gating one; the rest enrich session tracking.
var hookEvents = []string{"PreToolUse", "PostToolUse", "SessionStart", "Stop"}

func mutateClaudeHooks(install bool) error {
	self, err := os.Executable()
	if err != nil {
		return fmt.Errorf("无法定位自身可执行文件: %w", err)
	}
	command := self + " vibe-hook"

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	settingsPath := filepath.Join(home, ".claude", "settings.json")

	root := map[string]any{}
	if b, err := os.ReadFile(settingsPath); err == nil {
		_ = json.Unmarshal(b, &root)
	}

	hooks, _ := root["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}

	for _, ev := range hookEvents {
		entries := toEntryList(hooks[ev])
		entries = filterOutOurs(entries, command) // always drop existing ours (idempotent)
		if install {
			entries = append(entries, map[string]any{
				"matcher": "*",
				"hooks": []any{
					map[string]any{"type": "command", "command": command},
				},
			})
		}
		if len(entries) == 0 {
			delete(hooks, ev)
		} else {
			hooks[ev] = entries
		}
	}

	if len(hooks) == 0 {
		delete(root, "hooks")
	} else {
		root["hooks"] = hooks
	}

	_ = os.MkdirAll(filepath.Dir(settingsPath), 0o755)
	out, _ := json.MarshalIndent(root, "", "  ")
	if err := os.WriteFile(settingsPath, out, 0o644); err != nil {
		return err
	}
	if install {
		notice(os.Stdout, "完成", "Vibe Live hook 已安装")
		detail(os.Stdout, "配置文件", settingsPath)
	} else {
		notice(os.Stdout, "完成", "Vibe Live hook 已移除")
		detail(os.Stdout, "配置文件", settingsPath)
	}
	return nil
}

func toEntryList(v any) []any {
	if list, ok := v.([]any); ok {
		return list
	}
	return nil
}

// filterOutOurs removes any matcher-group whose hooks reference our command.
func filterOutOurs(entries []any, command string) []any {
	var kept []any
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			kept = append(kept, e)
			continue
		}
		inner, _ := m["hooks"].([]any)
		ours := false
		for _, h := range inner {
			hm, ok := h.(map[string]any)
			if !ok {
				continue
			}
			if cmd, _ := hm["command"].(string); cmd == command {
				ours = true
				break
			}
		}
		if !ours {
			kept = append(kept, e)
		}
	}
	return kept
}
