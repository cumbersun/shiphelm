package logic

import "testing"

func TestParseJSONText(t *testing.T) {
	t.Parallel()

	got := parseJSONText(`{"score":92}`)
	object, ok := got.(map[string]any)
	if !ok {
		t.Fatalf("expected map result, got %T", got)
	}
	if object["score"] != float64(92) {
		t.Fatalf("score = %v, want 92", object["score"])
	}

	raw := parseJSONText("plain-text")
	if raw != "plain-text" {
		t.Fatalf("raw = %v, want plain-text", raw)
	}
}
