package requirement_bug

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestMineAssignedBugResolver_UsesWorkItemAssignee(t *testing.T) {
	resolved, err := (MineAssignedBugResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "b"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	expr := resolved.Expression
	if strings.Contains(expr, "b.assignee_user_id") {
		t.Fatalf("mine assigned still filters bugs.assignee_user_id: %s", expr)
	}
	if !strings.Contains(expr, "assignee_user_id") {
		t.Fatalf("mine assigned missing work_items assignee: %s", expr)
	}
	if strings.Count(expr, "?") != 1 {
		t.Fatalf("mine assigned placeholder count=%d, want 1", strings.Count(expr, "?"))
	}
	if !strings.Contains(strings.ToUpper(expr), "EXISTS") {
		t.Fatalf("mine assigned should use EXISTS to avoid join amplification: %s", expr)
	}
}

func TestMineAssignedFieldUsesMineAssignedResolver(t *testing.T) {
	field := mustField(t, "mine_assigned")
	if _, ok := field.Resolver.(MineAssignedBugResolver); !ok {
		t.Fatalf("mine_assigned resolver type=%T, want MineAssignedBugResolver", field.Resolver)
	}
}
