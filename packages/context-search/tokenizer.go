// Package contextsearch owns the deterministic, storage-independent Context
// text normalization contract shared by Data writers and Backend readers.
package contextsearch

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const TokenizerVersion = 2

type Tokenizer struct{}

func (Tokenizer) Version() int { return TokenizerVersion }

func (Tokenizer) Terms(parts ...string) string {
	seen := make(map[string]struct{})
	terms := make([]string, 0)
	add := func(term string) {
		term = strings.TrimSpace(strings.ToLower(term))
		if term == "" {
			return
		}
		if _, ok := seen[term]; ok {
			return
		}
		seen[term] = struct{}{}
		terms = append(terms, term)
	}
	for _, part := range parts {
		tokenizeNormalized(norm.NFKC.String(part), add)
	}
	return strings.Join(terms, " ")
}

func tokenizeNormalized(value string, add func(string)) {
	runes := []rune(value)
	for i := 0; i < len(runes); {
		if unicode.Is(unicode.Han, runes[i]) {
			start := i
			for i < len(runes) && unicode.Is(unicode.Han, runes[i]) {
				i++
			}
			for _, value := range runes[start:i] {
				add(string(value))
			}
			for j := start; j+1 < i; j++ {
				add(string(runes[j : j+2]))
			}
			continue
		}
		if isIdentifierRune(runes[i]) {
			start := i
			for i < len(runes) && isIdentifierRune(runes[i]) {
				i++
			}
			addIdentifierTerms(string(runes[start:i]), add)
			continue
		}
		i++
	}
}

func addIdentifierTerms(value string, add func(string)) {
	value = strings.Trim(value, "_-. /:")
	if value == "" {
		return
	}
	add(value)
	coarse := strings.FieldsFunc(value, func(r rune) bool {
		switch r {
		case '_', '-', '.', '/', ':':
			return true
		default:
			return unicode.IsSpace(r)
		}
	})
	for _, item := range coarse {
		runes := []rune(item)
		start := 0
		for i := 1; i < len(runes); i++ {
			boundary := unicode.IsLower(runes[i-1]) && unicode.IsUpper(runes[i])
			boundary = boundary || unicode.IsDigit(runes[i-1]) != unicode.IsDigit(runes[i])
			if boundary {
				add(string(runes[start:i]))
				start = i
			}
		}
		if start < len(runes) {
			add(string(runes[start:]))
		}
	}
}

func isIdentifierRune(r rune) bool {
	if unicode.Is(unicode.Han, r) {
		return false
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) {
		return true
	}
	switch r {
	case '_', '-', '.', '/', ':':
		return true
	default:
		return false
	}
}
