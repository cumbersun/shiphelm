//go:build darwin

package platform

import "testing"

func TestMacOSAppNamesForCodexIncludesChatGPT(t *testing.T) {
	got := macOSAppNames("codex")
	want := []string{"Codex", "ChatGPT"}
	if len(got) != len(want) {
		t.Fatalf("len(app names) = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("appNames[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMacOSAppNamesDefault(t *testing.T) {
	got := macOSAppNames("claude")
	if len(got) != 1 || got[0] != "Claude" {
		t.Fatalf("app names = %#v, want [\"Claude\"]", got)
	}
}
