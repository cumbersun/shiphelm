package content

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const NormalizerVersion = 2

func NormalizeText(value string) string {
	normalized, _ := NormalizeTextWithLineMap(value)
	return normalized
}

func NormalizeTextWithLineMap(value string) (string, []int) {
	value = norm.NFKC.String(strings.TrimPrefix(value, "\ufeff"))
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	value = strings.ReplaceAll(value, "\t", "    ")

	lines := strings.Split(value, "\n")
	normalized := make([]string, 0, len(lines))
	lineMap := make([]int, 0, len(lines))
	previousBlank := true
	for index, line := range lines {
		line = strings.Map(func(r rune) rune {
			if r == '\n' || !unicode.IsControl(r) {
				return r
			}
			return -1
		}, line)
		line = strings.TrimRightFunc(line, unicode.IsSpace)
		blank := strings.TrimSpace(line) == ""
		if blank {
			if previousBlank {
				continue
			}
			line = ""
		}
		normalized = append(normalized, line)
		lineMap = append(lineMap, index+1)
		previousBlank = blank
	}
	for len(normalized) > 0 && normalized[len(normalized)-1] == "" {
		normalized = normalized[:len(normalized)-1]
		lineMap = lineMap[:len(lineMap)-1]
	}
	return strings.Join(normalized, "\n"), lineMap
}
