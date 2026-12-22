package logic

import (
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
)

func TestBuildBusinessHierarchyCondition_Equals_UsesLeafStrictMatch(t *testing.T) {
	resolver := queryengine.BusinessHierarchyResolver{
		BaseResolver: queryengine.DirectColumnResolver{Expression: "r.lead_business_id"},
		LeafAlias:    "r_lead_business_leaf",
		ParentAlias:  "r_lead_business_parent",
	}
	condition, args, joins, err := buildBusinessHierarchyCondition(
		resolver,
		operator.OpEquals,
		"biz-parent",
		queryengine.ResolveContext{ResourceAlias: "r"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(condition, "COALESCE(r_lead_business_leaf.id::text, (r.lead_business_id)::text)") {
		t.Fatalf("unexpected condition: %s", condition)
	}
	if strings.Contains(condition, "r_lead_business_parent.id::text = ?") {
		t.Fatalf("condition should not match parent directly: %s", condition)
	}
	if len(args) != 1 || args[0] != "biz-parent" {
		t.Fatalf("unexpected args: %#v", args)
	}
	if len(joins) < 2 {
		t.Fatalf("joins=%d", len(joins))
	}
}

func TestBuildBusinessHierarchyCondition_In_UsesLeafStrictMatch(t *testing.T) {
	resolver := queryengine.BusinessHierarchyResolver{
		BaseResolver: queryengine.DirectColumnResolver{Expression: "r.lead_business_id"},
		LeafAlias:    "r_lead_business_leaf",
		ParentAlias:  "r_lead_business_parent",
	}
	condition, args, _, err := buildBusinessHierarchyCondition(
		resolver,
		operator.OpIn,
		[]any{"biz-a", "biz-b"},
		queryengine.ResolveContext{ResourceAlias: "r"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(condition, "COALESCE(r_lead_business_leaf.id::text, (r.lead_business_id)::text) IN (?, ?)") {
		t.Fatalf("unexpected condition: %s", condition)
	}
	if strings.Contains(condition, "r_lead_business_parent.id::text IN") {
		t.Fatalf("condition should not match parent directly: %s", condition)
	}
	if len(args) != 2 || args[0] != "biz-a" || args[1] != "biz-b" {
		t.Fatalf("unexpected args: %#v", args)
	}
}
