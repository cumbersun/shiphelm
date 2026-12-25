package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/local-gateway/internal/config"
	"github.com/spf13/cobra"
)

// vibe-hook is invoked by Claude Code as a hook command (configured in
// ~/.claude/settings.json). It reads the hook event JSON from stdin, forwards it
// to the local gateway's /api/vibe/hook (which blocks for PreToolUse until the
// user decides), then emits the decision back to Claude Code on stdout.
//
// ⚠ NEEDS-VERIFICATION: the Claude Code hook input/output schema is isolated in
// claudeHookIn / emitDecision below; run with --debug to dump the real stdin shape.
var vibeHookDebug bool

var vibeHookCmd = &cobra.Command{
	Use:    "vibe-hook",
	Short:  "Claude Code hook 适配器（内部使用，由 ~/.claude/settings.json 调用）",
	Hidden: true,
	RunE:   runVibeHook,
}

func init() {
	vibeHookCmd.Flags().BoolVar(&vibeHookDebug, "debug", false, "把 stdin 原始内容写入 ~/.shiphelm-gateway/logs/vibe-hook.log")
	rootCmd.AddCommand(vibeHookCmd)
}

// claudeHookIn mirrors the Claude Code hook stdin payload (subset).
type claudeHookIn struct {
	SessionID     string         `json:"session_id"`
	Cwd           string         `json:"cwd"`
	HookEventName string         `json:"hook_event_name"`
	ToolName      string         `json:"tool_name"`
	ToolInput     map[string]any `json:"tool_input"`
	ToolResponse  any            `json:"tool_response"`
	Prompt        string         `json:"prompt"`
}

// hookPayload is the gateway upstream body (matches internal/vibe.HookPayload JSON).
type hookPayload struct {
	Tool        string         `json:"tool"`
	Event       string         `json:"event"`
	SessionID   string         `json:"sessionId"`
	Cwd         string         `json:"cwd,omitempty"`
	ProjectPath string         `json:"projectPath,omitempty"`
	Pid         int            `json:"pid,omitempty"`
	ToolUse     *hookToolUse   `json:"toolUse,omitempty"`
	Prompt      string         `json:"prompt,omitempty"`
}

type hookToolUse struct {
	Name   string `json:"name"`
	Input  any    `json:"input,omitempty"`
	Output any    `json:"output,omitempty"`
}

type approvalResp struct {
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func runVibeHook(_ *cobra.Command, _ []string) error {
	raw, _ := io.ReadAll(os.Stdin)
	if vibeHookDebug {
		appendHookLog(raw)
	}

	var in claudeHookIn
	_ = json.Unmarshal(raw, &in)

	event := mapHookEvent(in.HookEventName)
	payload := hookPayload{
		Tool:      "claude",
		Event:     event,
		SessionID: firstNonEmpty(in.SessionID, "unknown"),
		Cwd:       in.Cwd,
		Pid:       os.Getppid(),
		Prompt:    in.Prompt,
	}
	if event == "pre_tool_use" || event == "post_tool_use" {
		payload.ToolUse = &hookToolUse{Name: in.ToolName, Input: in.ToolInput, Output: in.ToolResponse}
	}

	resp, err := postHook(payload)
	if err != nil {
		// Fail-open: never block Claude Code on a gateway error.
		return nil
	}
	if event == "pre_tool_use" {
		emitDecision(resp)
	}
	return nil
}

// mapHookEvent translates Claude Code hook_event_name → gateway event.
func mapHookEvent(name string) string {
	switch name {
	case "PreToolUse":
		return "pre_tool_use"
	case "PostToolUse":
		return "post_tool_use"
	case "UserPromptSubmit":
		return "user_prompt"
	case "SessionStart":
		return "session_start"
	case "SessionEnd":
		return "session_end"
	case "Stop", "SubagentStop":
		return "stop"
	default:
		return "pre_tool_use"
	}
}

// emitDecision writes the Claude Code PreToolUse hook output (modern schema).
// allow → permissionDecision "allow"; deny → "deny".
func emitDecision(r *approvalResp) {
	decision := "allow"
	if r != nil && r.Action == "deny" {
		decision = "deny"
	}
	out := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       decision,
			"permissionDecisionReason": "Vibe Live: " + decisionReason(r),
		},
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
	// Exit code 2 with stderr is the legacy "block" signal; modern clients use the JSON above.
	if decision == "deny" {
		fmt.Fprintln(os.Stderr, "Vibe Live: 用户拒绝了该工具调用")
		os.Exit(2)
	}
}

func decisionReason(r *approvalResp) string {
	if r == nil || r.Reason == "" {
		return "user"
	}
	return r.Reason
}

func postHook(p hookPayload) (*approvalResp, error) {
	body, _ := json.Marshal(p)
	url := gatewayBaseURL() + "/api/vibe/hook"
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if secret := readLocalBridgeSecret(); secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := &http.Client{Timeout: 2 * time.Minute} // longer than the 60s approval timeout
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gateway hook returned HTTP %d", resp.StatusCode)
	}
	var r approvalResp
	_ = json.NewDecoder(resp.Body).Decode(&r)
	return &r, nil
}

func readLocalBridgeSecret() string {
	if secret := firstEnv("SHIPHELM_SHARED_SECRET", "BRIDGE_SHARED_SECRET"); secret != "" {
		return secret
	}
	if home, err := os.UserHomeDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(home, config.DefaultDataDirName, "bridge-token")); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return ""
}

// gatewayBaseURL discovers the running gateway: runtime.json → env → default.
func gatewayBaseURL() string {
	if home, err := os.UserHomeDir(); err == nil {
		if b, err := os.ReadFile(filepath.Join(home, config.DefaultDataDirName, "runtime.json")); err == nil {
			var rt struct {
				BaseURL string `json:"baseUrl"`
			}
			if json.Unmarshal(b, &rt) == nil && rt.BaseURL != "" {
				return rt.BaseURL
			}
		}
	}
	if p := firstEnv("SHIPHELM_GATEWAY_PORT", "CODRIVER_GATEWAY_PORT"); p != "" {
		if _, err := strconv.Atoi(p); err == nil {
			return "http://127.0.0.1:" + p
		}
	}
	return "http://127.0.0.1:18082"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func appendHookLog(raw []byte) {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, config.DefaultDataDirName, "logs")
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "vibe-hook.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), string(raw))
}
