package protocol

import "testing"

func TestConversationOriginsValidation(t *testing.T) {
	for _, origin := range []string{"*", "", "http://test.example", "https://test.example/", "https://test.example?q=x", "https://user@test.example", "https://test.example#", "https://*.example"} {
		if _, err := NormalizeConversationOrigins([]string{origin}); err == nil {
			t.Errorf("accepted %q", origin)
		}
	}
	for _, origin := range []string{"http://localhost:5173", "http://127.0.0.1:5173", "http://[::1]:5173", "https://test.example"} {
		got, err := NormalizeConversationOrigins([]string{origin, " " + origin + " "})
		if err != nil || len(got) != 1 || got[0] != origin {
			t.Errorf("origin=%s got=%v err=%v", origin, got, err)
		}
	}
}
