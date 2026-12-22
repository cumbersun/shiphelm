package handler

import (
	"testing"

	queryreqbug "gateai_aicp/apps/backend/internal/queryengine/sources/requirement_bug"
)

func TestBuildQuerySchemaResponseRequirementBug(t *testing.T) {
	resp := buildQuerySchemaResponse(queryreqbug.RequirementBugResource)
	if resp.Entity != "requirement_bug" {
		t.Fatalf("entity=%q, want requirement_bug", resp.Entity)
	}

	got := map[string]string{}
	for _, group := range resp.FieldGroups {
		for _, field := range group.Fields {
			got[field.Key] = field.Label
		}
	}

	want := map[string]string{
		"bug_no":         "缺陷编号",
		"bug_seq":        "缺陷编号",
		"title":          "标题",
		"status":         "状态",
		"severity":       "等级",
		"requirement_no": "需求编号",
		"assignee_user":  "经办人",
		"created_by":     "创建人",
		"mine_created":   "我创建的",
		"mine_assigned":  "我经办的",
		"created_at":     "创建时间",
		"updated_at":     "更新时间",
	}
	if len(got) != len(want) {
		t.Fatalf("schema fields=%v, want %v", got, want)
	}
	for key, label := range want {
		if got[key] != label {
			t.Fatalf("field %s label=%q, want %q", key, got[key], label)
		}
	}
	if _, ok := got["space_id"]; ok {
		t.Fatal("schema must not expose space_id")
	}
}
