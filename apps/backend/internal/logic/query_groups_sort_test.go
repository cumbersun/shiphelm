package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
)

func TestLessGroupSortKey_NullLast(t *testing.T) {
	a := groupSortKey{isNull: false, rank: 1, label: "P1", id: "P1"}
	b := groupSortKey{isNull: true}
	if !lessGroupSortKey(a, b) {
		t.Fatal("non-null should come before null")
	}
	if lessGroupSortKey(b, a) {
		t.Fatal("null should not come before non-null")
	}
}

func TestBuildGroupSortKey_EnumDefinitionOrder(t *testing.T) {
	enumRank := map[string]int{"P0": 0, "P1": 1, "P2": 2, "P3": 3}
	k0 := buildGroupSortKey("P0", groupSortByEnum, enumRank, nil)
	k2 := buildGroupSortKey("P2", groupSortByEnum, enumRank, nil)
	kUnknown := buildGroupSortKey("PX", groupSortByEnum, enumRank, nil)
	kNull := buildGroupSortKey(nil, groupSortByEnum, enumRank, nil)

	if !lessGroupSortKey(k0, k2) {
		t.Fatal("P0 should before P2 regardless of count")
	}
	if !lessGroupSortKey(k2, kUnknown) {
		t.Fatal("defined enum should before unknown")
	}
	if !lessGroupSortKey(kUnknown, kNull) {
		t.Fatal("unknown should before null")
	}
}

func TestBuildGroupSortKey_UserByDisplayName(t *testing.T) {
	labels := map[string]string{
		"u-b": "Bob",
		"u-a": "Alice",
	}
	bob := buildGroupSortKey("u-b", groupSortByUser, nil, labels)
	alice := buildGroupSortKey("u-a", groupSortByUser, nil, labels)
	if !lessGroupSortKey(alice, bob) {
		t.Fatal("Alice should before Bob by display name")
	}
	noName := buildGroupSortKey("u-z", groupSortByUser, nil, labels)
	if noName.label != "u-z" {
		t.Fatalf("fallback label=%q", noName.label)
	}
}

func TestClassifyGroupSortKind(t *testing.T) {
	if classifyGroupSortKind(&queryengine.Field{DataType: fieldtype.FieldUser}) != groupSortByUser {
		t.Fatal("user")
	}
	if classifyGroupSortKind(&queryengine.Field{
		DataType: fieldtype.FieldEnum,
		Resolver: queryengine.BusinessHierarchyResolver{
			BaseResolver: queryengine.DirectColumnResolver{Expression: "r.business_id"},
			LeafAlias:    "l",
			ParentAlias:  "p",
		},
	}) != groupSortByBusiness {
		t.Fatal("business hierarchy")
	}
	if classifyGroupSortKind(&queryengine.Field{DataType: fieldtype.FieldEnum}) != groupSortByEnum {
		t.Fatal("enum")
	}
	if classifyGroupSortKind(&queryengine.Field{
		DataType: fieldtype.FieldEnum,
		ColumnDisplay: &queryengine.ColumnDisplay{
			Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypeProject},
		},
	}) != groupSortByProject {
		t.Fatal("project")
	}
}

func TestSortGroupNodes_EnumInMemory(t *testing.T) {
	l := &SearchQueryLogic{}
	field := &queryengine.Field{Key: "priority", DataType: fieldtype.FieldEnum}
	nodes := []QueryGroupNode{
		{Key: "priority", Value: "P2", Count: 99},
		{Key: "priority", Value: "P0", Count: 1},
		{Key: "priority", Value: nil, Count: 3},
		{Key: "priority", Value: "P1", Count: 5},
	}
	got, err := l.sortGroupNodes("requirement", field, nodes)
	if err != nil {
		t.Fatal(err)
	}
	want := []any{"P0", "P1", "P2", nil}
	if len(got) != len(want) {
		t.Fatalf("len=%d", len(got))
	}
	for i := range want {
		if got[i].Value != want[i] {
			t.Fatalf("idx %d got=%v want=%v (count must not affect order)", i, got[i].Value, want[i])
		}
	}
}
