package logic

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	tagKindSystem        = "SYSTEM"
	tagKindCustom        = "CUSTOM"
	tagMaxHan            = 10
	tagMaxASCII          = 20
	maxCustomTagsPerItem = 10
)

func normalizeTagName(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func validateTagName(name string) error {
	if name == "" {
		return ErrTagNameRequired
	}
	if tagNameTooLong(name) {
		return ErrTagNameTooLong
	}
	return nil
}

func tagNameTooLong(name string) bool {
	n := utf8.RuneCountInString(name)
	if tagNameHasHan(name) {
		return n > tagMaxHan
	}
	return n > tagMaxASCII
}

func tagNameHasHan(name string) bool {
	for _, r := range name {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func normalizeTagKind(raw string) (string, error) {
	kind := strings.ToUpper(strings.TrimSpace(raw))
	if kind == "" {
		return tagKindCustom, nil
	}
	switch kind {
	case tagKindSystem, tagKindCustom:
		return kind, nil
	default:
		return "", ErrTagInvalidKind
	}
}
