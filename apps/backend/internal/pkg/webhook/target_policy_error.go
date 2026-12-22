package webhook

import (
	"errors"
	"net/url"
	"strings"
)

// TargetError contains only controlled diagnostics, never a URL or resolver error.
type TargetError struct {
	Code      string
	Reason    string
	Retryable bool
}

func (e *TargetError) Error() string {
	return "webhook target validation failed [" + e.Code + "]: " + e.Reason
}
func (e *TargetError) Is(target error) bool { return target == ErrUnsafeTarget && !e.Retryable }
func targetError(code, reason string) error { return &TargetError{Code: code, Reason: reason} }

// TargetFailureMessage unwraps HTTP errors without exposing their URL or credentials.
func TargetFailureMessage(err error) (string, bool) {
	var target *TargetError
	if errors.As(err, &target) {
		return target.Error(), true
	}
	return "", false
}

// TargetLogURL preserves routing information without credential/query values.
// Invalid URLs are omitted because parser errors can contain the raw input.
func TargetLogURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return "[invalid URL]"
	}
	u.User = nil
	u.Fragment = ""
	u.RawFragment = ""
	if u.RawQuery != "" {
		u.RawQuery = "[redacted]"
	}
	for _, marker := range []string{"/bot/v2/hook/", "/bot/hook/"} {
		if i := strings.Index(u.Path, marker); i >= 0 {
			u.Path = u.Path[:i+len(marker)] + "[redacted]"
			u.RawPath = ""
			break
		}
	}
	return u.String()
}
