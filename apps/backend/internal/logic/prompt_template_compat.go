package logic

import "strings"

type parsedPromptVersion struct {
	parts []int
}

func parsePromptTemplateVersion(value string) (parsedPromptVersion, bool) {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "v")
	if value == "" {
		return parsedPromptVersion{}, false
	}
	if idx := strings.IndexAny(value, "-+"); idx >= 0 {
		value = value[:idx]
	}
	pieces := strings.Split(value, ".")
	parts := make([]int, 0, len(pieces))
	for _, piece := range pieces {
		piece = strings.TrimSpace(piece)
		if piece == "" {
			return parsedPromptVersion{}, false
		}
		n := 0
		for _, r := range piece {
			if r < '0' || r > '9' {
				return parsedPromptVersion{}, false
			}
			n = n*10 + int(r-'0')
		}
		parts = append(parts, n)
	}
	for len(parts) < 3 {
		parts = append(parts, 0)
	}
	return parsedPromptVersion{parts: parts}, true
}

func comparePromptVersions(a, b parsedPromptVersion) int {
	n := len(a.parts)
	if len(b.parts) > n {
		n = len(b.parts)
	}
	for i := 0; i < n; i++ {
		left, right := 0, 0
		if i < len(a.parts) {
			left = a.parts[i]
		}
		if i < len(b.parts) {
			right = b.parts[i]
		}
		switch {
		case left < right:
			return -1
		case left > right:
			return 1
		}
	}
	return 0
}
