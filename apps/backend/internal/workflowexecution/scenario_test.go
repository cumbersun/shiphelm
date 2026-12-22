package workflowexecution

import (
	"encoding/json"
	"testing"
)

func collaborationSchema(t *testing.T) Schema {
	t.Helper()
	var s Schema
	if err := json.Unmarshal([]byte(`{"mode":"SCENARIO_FIELDS","profile":"ABEE_COLLABORATION","profileVersion":1,"targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","aiSuggestions":true,"fields":[{"key":"promotion"},{"key":"tsNotificationForms"},{"key":"seoAcceptance"},{"key":"riskAcceptance"},{"key":"securityAcceptance"},{"key":"gatepayContractChange","aiSuggestions":false}]}`), &s); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestCollaborationScenarioContract(t *testing.T) {
	s := collaborationSchema(t)
	fields, err := ResolveFields(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(fields) != 6 || fields[1].FormType != "MULTI_SELECT" || fields[0].Options[0].DisplayName != "是" {
		t.Fatalf("fields: %+v", fields)
	}
	values := Values{"promotion": "yes", "tsNotificationForms": []any{"group_message", "announcement"}, "seoAcceptance": "no", "riskAcceptance": "no", "securityAcceptance": "yes", "gatepayContractChange": "not_involved"}
	if err := ValidateForm(fields, values); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []any{[]any{}, []any{"none", "announcement"}, []any{"announcement", "announcement"}, []any{"unknown"}, "none"} {
		values["tsNotificationForms"] = invalid
		if ValidateForm(fields, values) == nil {
			t.Fatalf("accepted invalid TS: %v", invalid)
		}
	}
	s.Fields = s.Fields[:5]
	if _, err := ResolveFields(s); err == nil {
		t.Fatal("accepted incomplete profile")
	}
	var unknown Schema
	json.Unmarshal([]byte(`{"mode":"SCENARIO_FIELDS","profile":"ABEE_COLLABORATION","profileVersion":99,"targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"promotion"}]}`), &unknown)
	if _, err := ResolveFields(unknown); err == nil {
		t.Fatal("accepted unknown version")
	}
}
func TestCollaborationScenarioAIProtocol(t *testing.T) {
	s := collaborationSchema(t)
	fields, err := ResolveFields(s)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := Snapshot{ResolvedFormSchema: fields, AIEnabled: AIEnabled(s)}
	result := func(suggestions string) string {
		return "```workflow-result\n" + `{"schemaVersion":1,"instanceId":"i","stepId":"s","inputRevision":1,"outputs":[{"outputId":"form","type":"FORM","suggestions":` + suggestions + `}]} ` + "\n```"
	}
	for _, tt := range []struct{ json, status string }{
		{`{"tsNotificationForms":{"value":["announcement"],"reason":"通知"}}`, "SUCCEEDED"},
		{`{"tsNotificationForms":{"value":["none","announcement"]}}`, "FAILED"},
		{`{"gatepayContractChange":{"value":"l1"}}`, "FAILED"},
		{`{"promotion":{"value":"pending"}}`, "FAILED"},
	} {
		if _, status := ParseFORMResult(result(tt.json), "i", "s", 1, "form", snapshot); status != tt.status {
			t.Fatalf("%s: %s", tt.json, status)
		}
	}
}

func TestCollaborationScenarioVersionAndGraph(t *testing.T) {
	s := collaborationSchema(t)
	s.ProfileVersion = 0
	s.Fields[0], s.Fields[1] = s.Fields[1], s.Fields[0]
	fields, err := ResolveFields(s)
	if err != nil || fields[0].FieldKey != "tsNotificationForms" {
		t.Fatalf("legacy/order: %v %v", fields, err)
	}
	graph := Graph{Nodes: []Node{{ID: "c", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: s, StepGate: Gate{Mode: "USER_CONFIRM", Action: "SUBMIT_REVIEW_MATERIALS"}}}}
	raw, _ := json.Marshal(graph)
	if _, err := ParseGraph(raw); err != nil {
		t.Fatal(err)
	}
	graph.Nodes[0].OutputSchema.Profile = "ABEE_BASIC_INFO"
	raw, _ = json.Marshal(graph)
	if _, err := ParseGraph(raw); err == nil {
		t.Fatal("unsupported scenario accepted")
	}
	s.ProfileVersion = 99
	if _, err := ResolveFields(s); err == nil {
		t.Fatal("unknown version accepted")
	}
	s.ProfileVersion = 1
	s.Fields[1].Key = s.Fields[0].Key
	if _, err := ResolveFields(s); err == nil {
		t.Fatal("duplicate fields accepted")
	}
}
