package rolecatalog

import (
	"reflect"
	"testing"
)

func TestKeysMatchPrdOrder(t *testing.T) {
	want := []string{
		"PMO", "PD", "FE", "BE", "WBE", "ENGINE", "QC", "APPQC", "Design", "OPS", "INFRA",
		"HR", "TS", "BI", "SEO", "APP", "GA", "SEC", "DATA", "OTHER",
	}
	if got := Keys(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Keys() = %v, want PRD order %v", got, want)
	}
}

func TestCanonicalizeRoleAliases(t *testing.T) {
	tests := map[string]string{
		"PM":       "PMO",
		"PDO":      "PD",
		"API":      "BE",
		"TP":       "BE",
		"Engine":   "ENGINE",
		"DEV":      "BE",
		"ANDROID":  "APP",
		"FLUTTER":  "APP",
		"IOS":      "APP",
		"ARCH":     "BE",
		"RD":       "BE",
		"DBA":      "DATA",
		"ASO":      "SEO",
		"CONTENT":  "SEO",
		"QCO":      "QC",
		"UXO":      "Design",
		"VISUAL":   "Design",
		"DESIGN":   "Design",
		"UI":       "Design",
		"CD":       "Design",
		"HRBP":     "HR",
		"Admin":    "WBE",
		"TO":       "OTHER",
		"TST":      "OTHER",
		"OWNER":    "OTHER",
		"ONCALL":   "OTHER",
		"WATCHER":  "OTHER",
		"QC":       "QC",
		"DATA":     "DATA",
		" appqc ":  "APPQC",
		" design ": "Design",
	}
	for input, want := range tests {
		got, ok := CanonicalKey(input)
		if !ok || got != want {
			t.Errorf("CanonicalKey(%q) = %q, %v; want %q, true", input, got, ok, want)
		}
	}
	if _, ok := CanonicalKey("unlisted"); ok {
		t.Fatal("unknown role should not be a canonical role")
	}
}

func TestCanonicalizeRoleCandidatesKeepsRecognizedOrderAndFallsBackToOther(t *testing.T) {
	if got, want := CanonicalizeCandidates([]string{"Tao", "Engine", "DATA", "QCO", "RDJ"}), []string{"ENGINE", "DATA", "QC"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("CanonicalizeCandidates() = %v, want %v", got, want)
	}
	if got, want := CanonicalizeCandidates([]string{"unknown", "role"}), []string{"OTHER"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("CanonicalizeCandidates() unknown = %v, want %v", got, want)
	}
}
