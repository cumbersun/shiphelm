package vibe

import (
	"regexp"
	"strings"
)

// Risk classification for the PreToolUse approval panel.
//
//   - high   destructive + irreversible (rm -rf, git push --force, curl|bash, .env writes)
//   - medium writes files, network writes, external downloads
//   - low    read-only / local query
//
// Ported from Orbit apps/bridge/src/vibe/risk.ts. We only *color* the request;
// the user always decides. No whitelist auto-approval here.
var highPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\brm\s+(-[rRfF]+\s+|--recursive\s+|--force\s+)`),
	regexp.MustCompile(`\bgit\s+push\s+(-f\b|--force\b)`),
	regexp.MustCompile(`\bgit\s+reset\s+--hard\b`),
	regexp.MustCompile(`\bgit\s+clean\s+-[fxd]`),
	regexp.MustCompile(`\bcurl\s+[^|]*\|\s*(bash|sh|zsh)`),
	regexp.MustCompile(`\bwget\s+[^|]*\|\s*(bash|sh|zsh)`),
	regexp.MustCompile(`\bsudo\b`),
	regexp.MustCompile(`\bnpm\s+publish\b`),
	regexp.MustCompile(`(?i)\bdrop\s+(database|table)\b`),
	regexp.MustCompile(`\b(\.env|credentials|secret|private[_-]?key)\b`),
	regexp.MustCompile(`\bdd\s+if=`),
	regexp.MustCompile(`>\s*/dev/sd[a-z]`),
}

var mediumPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\b(curl|wget|fetch)\b`),
	regexp.MustCompile(`\b(npm|pnpm|yarn)\s+(install|add|remove)\b`),
	regexp.MustCompile(`\bgit\s+push\b`),
	regexp.MustCompile(`\bgit\s+commit\b`),
	regexp.MustCompile(`\bmkdir\b`),
	regexp.MustCompile(`\bmv\b`),
	regexp.MustCompile(`\bchmod\b`),
}

var writeToolRe = regexp.MustCompile(`(?i)^(edit|write|notebookedit|multiedit)$`)

// classifyRisk returns "low" | "medium" | "high" for a tool invocation.
func classifyRisk(toolName string, input any) string {
	text := extractText(toolName, input)
	for _, re := range highPatterns {
		if re.MatchString(text) {
			return "high"
		}
	}
	if writeToolRe.MatchString(toolName) {
		return "medium"
	}
	for _, re := range mediumPatterns {
		if re.MatchString(text) {
			return "medium"
		}
	}
	return "low"
}

// summarizeToolUse produces a short human-readable command/target string.
func summarizeToolUse(toolName string, input any) string {
	obj, ok := input.(map[string]any)
	if !ok {
		return toolName
	}
	if toolName == "Bash" {
		if cmd, ok := obj["command"].(string); ok {
			return cmd
		}
	}
	if fp, ok := obj["file_path"].(string); ok {
		return toolName + " " + fp
	}
	if p, ok := obj["path"].(string); ok {
		return toolName + " " + p
	}
	if cmd, ok := obj["command"].(string); ok {
		return cmd
	}
	return toolName
}

func extractText(toolName string, input any) string {
	parts := []string{toolName}
	if obj, ok := input.(map[string]any); ok {
		for _, v := range obj {
			if s, ok := v.(string); ok {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, " ")
}
