package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestBuildGroupsTree_OneLevel(t *testing.T) {
	rows := []map[string]interface{}{
		{"status": "todo", "__qe_count": int64(10)},
		{"status": nil, "__qe_count": int64(2)},
	}
	got := buildGroupsTree([]string{"status"}, rows)
	if len(got) != 2 {
		t.Fatalf("len=%d", len(got))
	}
	if got[0].Key != "status" || got[0].Value != "todo" || got[0].Count != 10 {
		t.Fatalf("first=%+v", got[0])
	}
	if got[0].Children != nil {
		t.Fatalf("leaf should omit children")
	}
	if got[1].Value != nil || got[1].Count != 2 {
		t.Fatalf("null group=%+v", got[1])
	}
}

func TestBuildGroupsTree_TwoLevelRollup(t *testing.T) {
	rows := []map[string]interface{}{
		{"status": "todo", "priority": "P0", "__qe_count": int64(1)},
		{"status": "todo", "priority": "P1", "__qe_count": int64(2)},
		{"status": "doing", "priority": "P0", "__qe_count": int64(3)},
	}
	got := buildGroupsTree([]string{"status", "priority"}, rows)
	if len(got) != 2 {
		t.Fatalf("parents=%d", len(got))
	}
	if got[0].Count != 3 || len(got[0].Children) != 2 {
		t.Fatalf("todo parent=%+v", got[0])
	}
	if got[1].Count != 3 || len(got[1].Children) != 1 {
		t.Fatalf("doing parent=%+v", got[1])
	}

	payload, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(payload) {
		t.Fatal("invalid json")
	}
}

func TestBusinessHierarchyGroupExpression_UsesLeafPriorityUUID(t *testing.T) {
	r := queryengine.BusinessHierarchyResolver{
		BaseResolver: queryengine.DirectColumnResolver{Expression: "r.business_id"},
		LeafAlias:    "r_initiator_business_leaf",
		ParentAlias:  "r_initiator_business_parent",
	}
	expr, joins, err := businessHierarchyGroupExpression(r, queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(expr, "r_initiator_business_leaf.id::text") {
		t.Fatalf("want leaf id, got %s", expr)
	}
	if strings.Contains(expr, "r_initiator_business_parent.id::text") {
		t.Fatalf("group expr should not merge to parent id: %s", expr)
	}
	if strings.Contains(expr, ".name") {
		t.Fatalf("group expr must not use name: %s", expr)
	}
	if len(joins) < 2 {
		t.Fatalf("joins=%d", len(joins))
	}
}

func TestValidateGroupByLengthMessage(t *testing.T) {
	// 仅校验错误文案约定：长度约束在 Groups 入口。
	l := &SearchQueryLogic{}
	_, err := l.Groups(&QueryGroupsRequest{
		Entity:  "requirement",
		GroupBy: nil,
	})
	if err == nil || err.Error() != "分组字段数量须为 1 至 3" {
		t.Fatalf("empty groupBy err=%v", err)
	}
	_, err = l.Groups(&QueryGroupsRequest{
		Entity: "requirement",
		GroupBy: []QueryGroupBy{
			{Key: "a"}, {Key: "b"}, {Key: "c"}, {Key: "d"},
		},
	})
	if err == nil || err.Error() != "分组字段数量须为 1 至 3" {
		t.Fatalf("too many groupBy err=%v", err)
	}
}
