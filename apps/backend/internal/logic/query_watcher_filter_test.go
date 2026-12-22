package logic

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestQueryRequirementWatcherFilter(t *testing.T) {
	resource, _ := getQueryResource("requirement")
	l := NewSearchQueryLogic(context.Background(), nil)
	for _, tc := range []struct {
		op       string
		value    any
		negative bool
		args     []any
	}{
		{"equals", "person-a", false, []any{"person-a"}},
		{"not_equals", "person-a", true, []any{"person-a"}},
		{"in", []any{"person-a", "person-b"}, false, []any{"person-a", "person-b"}},
		{"all_not_in", []any{"person-a", "person-b"}, true, []any{"person-a", "person-b"}},
		{"is_empty", nil, true, nil},
		{"is_not_empty", nil, false, nil},
	} {
		state := newQueryBuildState(resource)
		sql, args, err := l.buildFilterSQL(&QueryFilterNode{Field: "watcher", Operator: tc.op, Value: tc.value}, state)
		if err != nil {
			t.Fatalf("%s: %v", tc.op, err)
		}
		if !strings.Contains(sql, "requirement_participants") || !strings.Contains(sql, "WATCHER") || !strings.Contains(sql, "deleted_at IS NULL") {
			t.Fatalf("missing watcher scope: %s", sql)
		}
		if strings.HasPrefix(sql, "NOT EXISTS") != tc.negative {
			t.Fatalf("%s wrong existence predicate: %s", tc.op, sql)
		}
		if !reflect.DeepEqual(args, tc.args) {
			t.Fatalf("%s args=%v want=%v", tc.op, args, tc.args)
		}
	}
}
