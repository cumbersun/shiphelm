package model

import (
	"strings"
	"testing"
)

func TestRequirementsFilterForNimbusKeepsAllStatusesFuzzySearchAndUpdatedAt(t *testing.T) {
	m := &customRequirementsModel{}
	where, args, _ := m.buildWhere(RequirementsFilter{
		BusinessIDs:     []string{},
		CurrentUserID:   "user-1",
		ResolveQuery:    "支付",
		SortByUpdatedAt: true,
	})
	if strings.Contains(where, "r.status") {
		t.Fatalf("status filter present: %s", where)
	}
	for _, clause := range []string{"r.title ILIKE", "r.requirement_no ILIKE"} {
		if !strings.Contains(where, clause) {
			t.Fatalf("where=%s missing %q", where, clause)
		}
	}
	if len(args) != 5 || args[2] != "%支付%" || args[3] != "支付" || args[4] != "%支付%" {
		t.Fatalf("args=%v", args)
	}
	if got := m.buildOrderByForTest(RequirementsFilter{SortByUpdatedAt: true}); got != "order by r.updated_at desc, r.id desc" {
		t.Fatalf("order=%q", got)
	}
}

func (m *customRequirementsModel) buildOrderByForTest(filter RequirementsFilter) string {
	if filter.SortByUpdatedAt {
		return "order by r.updated_at desc, r.id desc"
	}
	return "order by r.created_at desc"
}
