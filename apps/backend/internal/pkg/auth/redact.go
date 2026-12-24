package auth

import (
	"errors"
	"net/url"
	"strings"
)

const redactedMarker = "[redacted]"

// RedactSecrets replaces raw and URL-escaped occurrences of any non-empty secret with [redacted].
func RedactSecrets(input string, secrets ...string) string {
	out := input
	for _, s := range secrets {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, redactedMarker)
		if escaped := url.QueryEscape(s); escaped != "" && escaped != s {
			out = strings.ReplaceAll(out, escaped, redactedMarker)
		}
	}
	return out
}

// SanitizeError ensures none of the provided secrets appear in the returned error text.
func SanitizeError(err error, secrets ...string) error {
	if err == nil {
		return nil
	}
	sanitized := RedactSecrets(err.Error(), secrets...)
	if sanitized == err.Error() {
		return err
	}
	return errors.New(sanitized)
}
