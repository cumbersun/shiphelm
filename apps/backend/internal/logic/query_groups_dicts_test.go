package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/queryengine"
)

func TestSyntheticItemForColumnJsonPath_Simple(t *testing.T) {
	item := syntheticItemForColumnJsonPath("$.priority", "P0")
	if item["priority"] != "P0" {
		t.Fatalf("%v", item)
	}
}

func TestSyntheticItemForColumnJsonPath_Business(t *testing.T) {
	item := syntheticItemForColumnJsonPath("$.leadBusinessId", "biz-1")
	if item["leadBusinessId"] != "biz-1" {
		t.Fatalf("%v", item)
	}
}

func TestSyntheticItemForColumnJsonPath_RoleUser(t *testing.T) {
	item := syntheticItemForColumnJsonPath("$.members[roleKey=PD].users[*].userId", "user-1")
	members, _ := item["members"].([]any)
	if len(members) != 1 {
		t.Fatalf("members=%v", item)
	}
	m0, _ := members[0].(map[string]interface{})
	if m0["roleKey"] != "PD" {
		t.Fatalf("roleKey=%v", m0["roleKey"])
	}
	users, _ := m0["users"].([]any)
	u0, _ := users[0].(map[string]interface{})
	if u0["userId"] != "user-1" {
		t.Fatalf("userId=%v", u0["userId"])
	}
}

func TestBuildGroupDictItems_CollectsGroupByValues(t *testing.T) {
	state := &queryBuildState{
		fieldMap: map[string]*queryengine.Field{
			"priority": {
				Key: "priority",
				ColumnDisplay: &queryengine.ColumnDisplay{
					JsonPath: "$.priority",
					Resolver: &queryengine.DictResolverRef{Type: queryengine.DictResolverTypePriority},
					DictKey:  "priority",
				},
			},
		},
	}
	nodes := []QueryGroupNode{
		{Key: "priority", Value: "P2", Count: 1},
		{Key: "priority", Value: "P0", Count: 2},
	}
	items := buildGroupDictItems(state, []string{"priority"}, nodes)
	if len(items) != 2 {
		t.Fatalf("items=%d", len(items))
	}
}
