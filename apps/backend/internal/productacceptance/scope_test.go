package productacceptance

import "testing"

func TestReviewScopeOnlyRegularRequirements(t *testing.T) {
	for _, name := range []string{"快速优化", "技术需求", "", "日常事务"} {
		if reviewScopeAllowed(name, "child", []string{"child", "root"}, BusinessScope{}) {
			t.Fatalf("nonregular template %q admitted", name)
		}
	}
	if !reviewScopeAllowed("常规需求", "child", []string{"child", "root"}, BusinessScope{}) {
		t.Fatal("empty configuration must allow regular requirements")
	}
}
func TestBusinessScopeMatchesConfiguredLevels(t *testing.T) {
	for _, tc := range []struct {
		name, id string
		path     []string
		scope    BusinessScope
		want     bool
	}{
		{"level1 itself", "root", []string{"root"}, BusinessScope{Level1IDs: []string{"root"}}, true},
		{"level1 descendant", "child", []string{"child", "root"}, BusinessScope{Level1IDs: []string{"root"}}, true},
		{"level1 deeper descendant", "leaf", []string{"leaf", "child", "root"}, BusinessScope{Level1IDs: []string{"root"}}, true},
		{"level2 itself", "child", []string{"child", "root"}, BusinessScope{Level2IDs: []string{"child"}}, true},
		{"level2 sibling", "sibling", []string{"sibling", "root"}, BusinessScope{Level2IDs: []string{"child"}}, false},
		{"level2 parent", "root", []string{"root"}, BusinessScope{Level2IDs: []string{"child"}}, false},
		{"level2 does not inherit", "leaf", []string{"leaf", "child", "root"}, BusinessScope{Level2IDs: []string{"child"}}, false},
		{"unconfigured", "child", []string{"child", "root"}, BusinessScope{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.scope.Matches(tc.id, tc.path); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
			if got := reviewScopeAllowed("常规需求", tc.id, tc.path, tc.scope); got == tc.want {
				t.Fatal("pool exclusion must share matching rule")
			}
		})
	}
}
