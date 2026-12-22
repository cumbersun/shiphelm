package logic

import "testing"

func TestNormalizeProjectLevel(t *testing.T) {
	t.Parallel()

	t.Run("defaults to A when empty and allowDefault", func(t *testing.T) {
		t.Parallel()
		got, err := normalizeProjectLevel("", true)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got != "A" {
			t.Fatalf("got %q, want A", got)
		}
	})

	t.Run("keeps empty when allowDefault is false", func(t *testing.T) {
		t.Parallel()
		got, err := normalizeProjectLevel("  ", false)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if got != "" {
			t.Fatalf("got %q, want empty", got)
		}
	})

	t.Run("accepts S A B C case-insensitively", func(t *testing.T) {
		t.Parallel()
		cases := map[string]string{"s": "S", "A": "A", " b ": "B", "C": "C"}
		for raw, want := range cases {
			got, err := normalizeProjectLevel(raw, false)
			if err != nil {
				t.Fatalf("raw=%q unexpected err: %v", raw, err)
			}
			if got != want {
				t.Fatalf("raw=%q got %q, want %q", raw, got, want)
			}
		}
	})

	t.Run("rejects unknown values", func(t *testing.T) {
		t.Parallel()
		_, err := normalizeProjectLevel("Z", true)
		if err == nil {
			t.Fatal("expected error")
		}
		if err.Error() != "projectLevel must be one of: S, A, B, C" {
			t.Fatalf("unexpected err: %v", err)
		}
	})
}
