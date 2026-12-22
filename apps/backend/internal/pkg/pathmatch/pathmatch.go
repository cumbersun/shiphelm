package pathmatch

import "strings"

func isWildcardSegment(p string) bool {
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
		return true
	}
	// go-zero style route param :id
	if strings.HasPrefix(p, ":") && len(p) > 1 {
		return true
	}
	return false
}

// MatchPathWithParams reports whether actualPath matches patternPath segment by segment.
// Wildcards: `{name}` (inner) or `:name` (go-zero route style).
func MatchPathWithParams(patternPath, actualPath string) bool {
	patternParts := strings.Split(patternPath, "/")
	actualParts := strings.Split(actualPath, "/")
	if len(patternParts) != len(actualParts) {
		return false
	}
	for i := 0; i < len(patternParts); i++ {
		p := patternParts[i]
		a := actualParts[i]
		if isWildcardSegment(p) {
			continue
		}
		if p != a {
			return false
		}
	}
	return true
}
