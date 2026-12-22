package providersetup

import (
	"regexp"
	"strconv"
	"strings"
)

var semanticCLIVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
var cursorCLIVersion = regexp.MustCompile(`^[0-9]{4}\.[0-9]{2}\.[0-9]{2}-[A-Za-z0-9._-]+$`)

// The official installer selects its release. Retain the measured version,
// while rejecting versions older than the native protocols verified here.
func compatibleCLIVersion(provider, output string) (string, bool) {
	version := strings.TrimSpace(output)
	minimum := [3]int{}
	switch provider {
	case "codex":
		if !strings.HasPrefix(version, "codex-cli ") {
			return "", false
		}
		version = strings.TrimPrefix(version, "codex-cli ")
		minimum = [3]int{0, 167, 0}
	case "claude":
		if !strings.HasSuffix(version, " (Claude Code)") {
			return "", false
		}
		version = strings.TrimSuffix(version, " (Claude Code)")
		minimum = [3]int{2, 1, 322}
	case "cursor":
		if !cursorCLIVersion.MatchString(version) {
			return "", false
		}
		minimum = [3]int{2026, 11, 11}
	default:
		return "", false
	}
	numeric := version
	if provider == "cursor" {
		numeric = strings.SplitN(version, "-", 2)[0]
	} else if !semanticCLIVersion.MatchString(version) {
		return "", false
	}
	parts := strings.Split(numeric, ".")
	values := [3]int{}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return "", false
		}
		values[i] = n
	}
	for i, n := range values {
		if n > minimum[i] {
			return version, true
		}
		if n < minimum[i] {
			return "", false
		}
	}
	return version, true
}
