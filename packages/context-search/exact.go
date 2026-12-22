package contextsearch

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ExactExtractorVersion is independent from parser and recall-tokenizer
// versions. Existing parsed text can therefore be re-derived without parsing
// the source file again.
const ExactExtractorVersion = 1

// NormalizeExact applies the shared normalization contract used by both index
// writers and Backend's final exact-match verification.
func NormalizeExact(value string) string {
	value = strings.ToLower(norm.NFKC.String(value))
	return strings.Join(strings.Fields(value), " ")
}

// ExactQuery returns the normalized exact key when a query has enough stable
// structure to require a hard exact match. Natural-language queries remain in
// recall mode.
func ExactQuery(query string) (string, bool) {
	value := NormalizeExact(query)
	if value == "" {
		return "", false
	}
	if unquoted, ok := unwrapExactQuote(value); ok {
		return unquoted, unquoted != ""
	}
	if exactIdentifier(value) {
		return value, true
	}
	for _, token := range exactLexemes(value) {
		if exactIdentifier(token) {
			return token, true
		}
	}
	return "", false
}

// QuotedExactQuery returns the normalized contents of a fully quoted query.
// Callers can use this to select a phrase-capable index path while retaining
// ExactQuery's final truth check.
func QuotedExactQuery(query string) (string, bool) {
	return unwrapExactQuote(NormalizeExact(query))
}

// ExactTerms extracts stable identifiers from source fields. The returned
// slice is deterministic and de-duplicated so it can be stored as a MongoDB
// multikey equality index.
func ExactTerms(parts ...string) []string {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	add := func(value string) {
		value = NormalizeExact(value)
		if value == "" {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	for _, part := range parts {
		if exact, hard := ExactQuery(part); hard {
			add(exact)
		}
		for _, token := range exactLexemes(NormalizeExact(part)) {
			if exactIdentifier(token) {
				add(token)
			}
		}
	}
	return result
}

func unwrapExactQuote(value string) (string, bool) {
	runes := []rune(value)
	if len(runes) < 2 {
		return "", false
	}
	pairs := map[rune]rune{'"': '"', '\'': '\'', '“': '”', '‘': '’'}
	closing, ok := pairs[runes[0]]
	if !ok || runes[len(runes)-1] != closing {
		return "", false
	}
	return strings.TrimSpace(string(runes[1 : len(runes)-1])), true
}

func exactIdentifier(value string) bool {
	if strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	if strings.ContainsAny(value, "_:/") {
		return true
	}
	if strings.Count(value, "-") >= 2 {
		return true
	}
	if dot := strings.LastIndexByte(value, '.'); dot > 0 && dot < len(value)-1 {
		extension := value[dot+1:]
		if len(extension) <= 10 && allLettersOrDigits(extension) {
			return true
		}
	}
	letters, digits := 0, 0
	for _, r := range value {
		switch {
		case unicode.IsLetter(r):
			letters++
		case unicode.IsDigit(r):
			digits++
		}
	}
	return len([]rune(value)) >= 8 && letters > 0 && digits > 0
}

func exactLexemes(value string) []string {
	runes := []rune(value)
	result := make([]string, 0)
	for i := 0; i < len(runes); {
		if !isIdentifierRune(runes[i]) {
			i++
			continue
		}
		start := i
		for i < len(runes) && isIdentifierRune(runes[i]) {
			i++
		}
		token := strings.Trim(string(runes[start:i]), "_-. /:")
		if token != "" {
			result = append(result, token)
		}
	}
	return result
}

func allLettersOrDigits(value string) bool {
	for _, r := range value {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return false
		}
	}
	return value != ""
}
