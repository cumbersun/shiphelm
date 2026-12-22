package workflowexecution

import (
	"encoding/json"
	"github.com/google/uuid"
	"testing"
)

func TestManualCompletionFieldsUsePinnedGraph(t *testing.T) {
	raw := json.RawMessage(`{"nodes":[{"id":"a","name":"基本信息","outputs":[{"type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"},{"key":"description"}]}},{"id":"b","outputs":[{"type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"title"}]}},{"id":"docs","outputs":[{"type":"MARKDOWN","required":true}]}]}`)
	groups, required, err := manualCompletionGroups(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Fields) != 2 || !required {
		t.Fatalf("unexpected groups: %+v, %v", groups, required)
	}
}
func TestManualCompletionRejectsUnknownConfiguredField(t *testing.T) {
	_, _, err := manualCompletionGroups(json.RawMessage(`{"nodes":[{"id":"a","outputs":[{"type":"FORM"}],"outputSchema":{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"status"}]}}]}`))
	if err == nil {
		t.Fatal("must reject unwritable fields")
	}
}

func TestManualCompletionIncludesCollaborationCatalog(t *testing.T) {
	graph := Graph{Nodes: []Node{{ID: "roles", Name: "角色协同", Outputs: []OutputDeclaration{{Type: "FORM"}}, OutputSchema: collaborationSchema(t)}}}
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	groups, _, err := manualCompletionGroups(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || len(groups[0].Fields) != 6 {
		t.Fatalf("missing role fields: %+v", groups)
	}
	invalid := Values{"promotion": "no", "tsNotificationForms": []string{"none", "announcement"}, "seoAcceptance": "no", "riskAcceptance": "no", "securityAcceptance": "no", "gatepayContractChange": "not_involved"}
	if ValidateForm(groups[0].Fields, invalid) == nil {
		t.Fatal("exclusive TS selection accepted")
	}
}

func TestManualReviewGroupsWriteRelationsTogether(t *testing.T) {
	groups := []ManualCompletionGroup{{ID: "lead", Schema: Schema{Mode: "ENTITY_FIELDS"}}, {ID: "iteration", Schema: Schema{Mode: "ENTITY_FIELDS"}}}
	calls := 0
	r := Runtime{WriteValues: func(values Values) error {
		calls++
		if len(values) != 2 || values["lead_business_id"] != "lead" || values["iteration_id"] != "iteration" {
			t.Fatalf("split relation update: %v", values)
		}
		return nil
	}}
	if err := r.writeManualGroups(groups, map[string]Values{"lead": {"lead_business_id": "lead"}, "iteration": {"iteration_id": "iteration"}}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("writes=%d", calls)
	}
}

func TestRequirementReviewValidatesOnlyConfiguredFields(t *testing.T) {
	fields, err := ResolveFields(Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "actual_proposer"}, {Key: "info_review_sites"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = ValidateForm(fields, Values{"actual_proposer": "", "info_review_sites": []any{"NONE"}}); err != nil {
		t.Fatal(err)
	}
	if ValidateForm(fields, Values{"actual_proposer": "", "info_review_sites": []any{}}) == nil {
		t.Fatal("selected required field was not validated")
	}
	if ValidateForm(fields, Values{"actual_proposer": "", "info_review_sites": []any{"NONE"}, "title": "extra"}) == nil {
		t.Fatal("unconfigured field accepted")
	}
}

func TestSaveReviewFormAllowsOtherSelectedMissingRequiredValue(t *testing.T) {
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "info_review_sites"}}}
	wrote := false
	r := Runtime{WriteValues: func(Values) error { wrote = true; return nil }}
	err := r.writeFormValues(schema, Values{"title": "changed"}, Values{"title": "changed", "info_review_sites": []any{}})
	if err != nil || !wrote {
		t.Fatalf("unrelated required field blocked autosave: %v %v", err, wrote)
	}
}

func TestSaveReviewFormRejectsInvalidChangedField(t *testing.T) {
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "info_review_sites"}}}
	r := Runtime{WriteValues: func(Values) error { t.Fatal("invalid update written"); return nil }}
	if err := r.writeFormValues(schema, Values{"title": ""}, Values{"title": "", "info_review_sites": []any{}}); err == nil {
		t.Fatal("empty required changed field accepted")
	}
	if err := r.writeFormValues(schema, Values{"unknown": "x"}, Values{}); err == nil {
		t.Fatal("unconfigured field accepted")
	}
}

func TestAnyTaskStatusManualViewUsesReprocessablePermission(t *testing.T) {
	for _, status := range []string{"pending", "in_progress", "completed", "cancelled", "skipped"} {
		t.Run(status, func(t *testing.T) {
			r := Runtime{TaskStatus: status, Publication: Publication{Graph: json.RawMessage(`{"nodes":[]}`)}, CheckWritable: func() error { return fail(409, "TASK_NOT_MUTABLE", "blocked") }, CheckReprocessable: func() error { return nil }}
			if _, err := r.ManualCompletionView(); err != nil {
				t.Fatal(err)
			}
			r.CheckReprocessable = func() error { return fail(403, "FORBIDDEN", "denied") }
			if _, err := r.ManualCompletionView(); err == nil {
				t.Fatal("permission bypass")
			}
		})
	}
}

func TestManualCompletionAllowsEmptyArtifactsWithRequiredNodeOutput(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	var graph Graph
	if err := json.Unmarshal(r.Publication.Graph, &graph); err != nil {
		t.Fatal(err)
	}
	graph.Nodes = append(graph.Nodes, Node{ID: "docs", Outputs: []OutputDeclaration{{ID: "doc", Type: "MARKDOWN", Required: true}}})
	r.Publication.Graph, _ = json.Marshal(graph)
	view, err := r.ManualCompletionView()
	if err != nil {
		t.Fatal(err)
	}
	if view["requiresDocument"] != false {
		t.Error("manual completion must advertise optional attachments")
	}
	groups := view["groups"].([]ManualCompletionGroup)
	completed := false
	r.CompleteManualTask = func() error { completed = true; return nil }
	result, err := r.CompleteManually(ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: r.Publication.ID, BaseHash: view["baseHash"].(string), Values: map[string]Values{"roles": groups[0].Values}, ArtifactIDs: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if !completed || result["taskStatus"] != "completed" {
		t.Fatalf("task not completed: %v", result)
	}
	var count int64
	if err := r.DB.Model(&manualCompletion{}).Where("work_item_id = ?", r.TaskID).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("missing audit record: count=%d error=%v", count, err)
	}
}
