package enums

import (
	"reflect"
	"testing"
)

func TestBugTypeOptionsMatchProductOrder(t *testing.T) {
	want := []string{
		"functional",
		"feature_missing",
		"ui",
		"config",
		"requirement_design",
		"experience",
		"tracking",
		"i18n",
		"security",
		"performance",
		"compatibility",
		"edge_case",
		"legacy",
		"requirement_optimization",
		"qc_unnotified",
		"network_stutter",
		"external",
	}

	got := make([]string, 0, len(BugTypeOptions))
	for _, option := range BugTypeOptions {
		got = append(got, option.Value)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("bug type order=%v want=%v", got, want)
	}
}

func TestBugTypeLegacyOptionsAreNotSelectable(t *testing.T) {
	selectable := make(map[string]struct{}, len(BugTypeOptions))
	for _, option := range BugTypeOptions {
		selectable[option.Value] = struct{}{}
	}
	for _, option := range BugTypeLegacyOptions {
		if _, ok := selectable[option.Value]; ok {
			t.Fatalf("legacy bug type %q must not be selectable", option.Value)
		}
	}
}
