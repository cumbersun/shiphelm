package workflowexecution

import (
	"fmt"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"testing"
)

func TestFORMResultContract(t *testing.T) {
	schema := Schema{Fields: []Field{{Key: "title"}}}
	yes := true
	schema.Fields[0].AISuggestions = &yes
	fields, _ := ResolveFields(Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: schema.Fields})
	snapshot := Snapshot{ResolvedFormSchema: fields, AIEnabled: map[string]bool{"title": true}}
	valid := "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":{"title":{"value":"建议名称","reason":"更明确"}}}]}` + "\n```"
	result, status := ParseFORMResult(valid, "i", "s", 1, "form", snapshot)
	if status != "SUCCEEDED" || result["title"].Value != "建议名称" {
		t.Fatal(status, result)
	}
	for _, text := range []string{valid + valid, "```workflow-result\n{}\n```", valid + "\n```workflow-result\n{}\n```"} {
		if _, s := ParseFORMResult(text, "i", "s", 1, "form", snapshot); s != "FAILED" {
			t.Fatal(s)
		}
	}
	if _, s := ParseFORMResult(valid, "other", "s", 1, "form", snapshot); s != "FAILED" {
		t.Fatal("foreign identity", s)
	}
	if _, s := ParseFORMResult("普通聊天", "i", "s", 1, "form", snapshot); s != "NO_OUTPUT" {
		t.Fatal(s)
	}
	snapshot.AIEnabled["title"] = false
	if _, s := ParseFORMResult(valid, "i", "s", 1, "form", snapshot); s != "FAILED" {
		t.Fatal("disabled field", s)
	}
}

func TestFORMUncertainRequiredSuggestionDoesNotDiscardOtherSuggestions(t *testing.T) {
	fields, err := ResolveFields(Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "info_review_client_types"}}})
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{ResolvedFormSchema: fields, AIEnabled: map[string]bool{"title": true, "info_review_client_types": true}}
	for _, value := range []string{`[]`, `null`} {
		text := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":{"title":{"value":"新标题"},"info_review_client_types":{"value":%s,"reason":"无法判断，待确认"}}}]}`, value) + "\n```"
		suggestions, status := ParseFORMResult(text, "i", "s", 1, "form", snapshot)
		if status != "SUCCEEDED" || len(suggestions) != 1 || suggestions["title"].Value != "新标题" {
			t.Fatalf("%s: %s %#v", value, status, suggestions)
		}
	}
	for _, f := range fields {
		if f.FieldKey == "info_review_client_types" && fieldwriter.ValidateValue(f, []string{}) == nil {
			t.Fatal("submission must still reject empty required selection")
		}
	}
}

func TestFORMEmptySuggestionKeepsValidationBoundaries(t *testing.T) {
	fields, _ := ResolveFields(Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "info_review_client_types"}, {Key: "collaboration_business_ids"}}})
	snapshot := Snapshot{ResolvedFormSchema: fields, AIEnabled: map[string]bool{"title": true, "info_review_client_types": true, "collaboration_business_ids": true}}
	for _, tc := range []struct {
		name, key, value, status string
		count                    int
	}{
		{"blank title", "title", `"  "`, "SUCCEEDED", 0},
		{"wrong multi type", "info_review_client_types", `""`, "FAILED", 0},
		{"invalid option", "info_review_client_types", `["invented"]`, "FAILED", 0},
		{"valid option", "info_review_client_types", `["web"]`, "SUCCEEDED", 1},
		{"optional clear", "collaboration_business_ids", `[]`, "SUCCEEDED", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text := "```workflow-result\n" + fmt.Sprintf(`{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":{%q:{"value":%s}}}]}`, tc.key, tc.value) + "\n```"
			result, status, reason := parseFORMResult(text, "i", "s", 1, "form", snapshot)
			if status != tc.status || len(result) != tc.count {
				t.Fatalf("%s %#v", status, result)
			}
			if status == "FAILED" && reason == "" {
				t.Fatal("missing field-specific diagnostic")
			}
			snapshot.AIEnabled[tc.key] = false
			if _, status := ParseFORMResult(text, "i", "s", 1, "form", snapshot); status != "FAILED" {
				t.Fatal("disabled field accepted")
			}
			snapshot.AIEnabled[tc.key] = true
		})
	}
}
