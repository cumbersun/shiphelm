package feedback

import (
	"errors"
	"strings"
	"testing"
)

func TestRequestFingerprintUsesCanonicalJSONAndRoute(t *testing.T) {
	a, err := RequestFingerprint("POST", "/api/feedbacks", []byte(`{"title":"反馈","fields":{"a":1,"b":2}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := RequestFingerprint("POST", "/api/feedbacks", []byte(`{ "fields": {"b":2,"a":1}, "title":"反馈" }`))
	if err != nil || a != b {
		t.Fatalf("same request has different fingerprint: %v", err)
	}
	for _, request := range []struct{ method, path, body string }{
		{"PATCH", "/api/feedbacks", `{"title":"反馈","fields":{"a":1,"b":2}}`},
		{"POST", "/api/feedbacks/another", `{"title":"反馈","fields":{"a":1,"b":2}}`},
		{"POST", "/api/feedbacks", `{"title":"变化","fields":{"a":1,"b":2}}`},
	} {
		c, err := RequestFingerprint(request.method, request.path, []byte(request.body))
		if err != nil || c == a {
			t.Fatalf("distinct requests must conflict: %v", err)
		}
	}
	for _, body := range []string{`{`, `{} {}`, `{"id":1,"id":2}`, `{"fields":{"value":1,"value":2}}`, `[]`, `null`} {
		if _, err := RequestFingerprint("POST", "/api/feedbacks", []byte(body)); err == nil {
			t.Fatalf("accepted ambiguous body: %s", body)
		}
	}
}

func TestStableIdempotencyHeaderRequired(t *testing.T) {
	for _, test := range []struct{ key, operation, want string }{
		{"stable", "", "stable"}, {"", "legacy-operation", "legacy-operation"},
		{"stable", "different-operation", "stable"},
		{strings.Repeat("a", 128), "", strings.Repeat("a", 128)},
	} {
		key, err := IdempotencyKey(test.key, test.operation)
		if err != nil || key != test.want {
			t.Fatalf("key=%q err=%v", key, err)
		}
	}
	for _, key := range []string{"", " ", "a\nb", "a\x00b", strings.Repeat("a", 129)} {
		if _, err := IdempotencyKey(key, ""); !errors.Is(err, ErrIdempotencyKeyRequired) {
			t.Fatalf("key=%q err=%v", key, err)
		}
	}
}
