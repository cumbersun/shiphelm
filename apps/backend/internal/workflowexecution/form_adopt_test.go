package workflowexecution

import (
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"strings"
	"testing"
)

func TestAdoptWritesBusinessFieldWithoutSavingOtherDrafts(t *testing.T) {
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "description"}}}
	current := Values{"title": "原始标题", "description": "真实描述"}
	out := Output{BaseValues: Values{"title": "原始标题", "description": "真实描述"}, DraftValues: Values{"title": "未保存标题", "description": "不应写入的草稿"}, FieldSources: Values{}, SuggestionVersion: 2, AISuggestions: map[string]Suggestion{"title": {Value: "建议标题"}}}
	step := Step{InputSnapshot: Snapshot{AIEnabled: map[string]bool{"title": true}, ResolvedFormSchema: []fieldwriter.Writer{{FieldKey: "title", Required: true, FormType: "TEXT"}}}}
	writes := 0
	r := Runtime{ReadValues: func() (Values, error) { return current, nil }, WriteValues: func(changes Values) error {
		writes++
		if len(changes) != 1 || changes["title"] != "建议标题" {
			t.Fatalf("unexpected write: %v", changes)
		}
		current["title"] = changes["title"]
		return nil
	}}
	req := AdoptFormRequest{ExpectedSuggestionVersion: 2, FieldKeys: []string{"title"}}
	if err := r.adoptFormValues(schema, &step, &out, req); err != nil {
		t.Fatal(err)
	}
	if writes != 1 || current["title"] != "建议标题" || out.BaseValues["title"] != "建议标题" || out.DraftValues["title"] != "建议标题" || out.DraftValues["description"] != "不应写入的草稿" {
		t.Fatalf("wrong adoption: %+v %+v", current, out)
	}
	if err := r.adoptFormValues(schema, &step, &out, req); err != nil {
		t.Fatal(err)
	}
	if writes != 1 {
		t.Fatal("retry rewrote business data")
	}
}

func TestAdoptRejectsInvalidOrStaleSuggestionsBeforeWriting(t *testing.T) {
	for _, name := range []string{"stale", "unknown", "disabled", "required", "conflict", "writer_failure"} {
		t.Run(name, func(t *testing.T) {
			schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}}}
			out := Output{BaseValues: Values{"title": "old"}, DraftValues: Values{"title": "draft"}, FieldSources: Values{}, SuggestionVersion: 1, AISuggestions: map[string]Suggestion{"title": {Value: "new"}}}
			step := Step{InputSnapshot: Snapshot{AIEnabled: map[string]bool{"title": true}, ResolvedFormSchema: []fieldwriter.Writer{{FieldKey: "title", Required: true, FormType: "TEXT"}}}}
			current := Values{"title": "old"}
			req := AdoptFormRequest{ExpectedSuggestionVersion: 1, FieldKeys: []string{"title"}}
			switch name {
			case "stale":
				req.ExpectedSuggestionVersion = 0
			case "unknown":
				req.FieldKeys = []string{"status"}
			case "disabled":
				step.InputSnapshot.AIEnabled["title"] = false
			case "required":
				out.AISuggestions["title"] = Suggestion{Value: ""}
			case "conflict":
				current["title"] = "external"
			}
			writes := 0
			r := Runtime{ReadValues: func() (Values, error) { return current, nil }, WriteValues: func(Values) error { writes++; return errors.New("write failed") }}
			if r.adoptFormValues(schema, &step, &out, req) == nil {
				t.Fatal("must reject")
			}
			if name != "writer_failure" && writes != 0 {
				t.Fatal("invalid request wrote fields")
			}
			if out.BaseValues["title"] != "old" || out.DraftValues["title"] != "draft" || len(out.FieldSources) != 0 {
				t.Fatal("failed adoption changed display state")
			}
		})
	}
}

func TestAdoptCollaborationPreservesRealUnselectedValues(t *testing.T) {
	schema := collaborationSchema(t)
	fields, err := ResolveFields(schema)
	if err != nil {
		t.Fatal(err)
	}
	current := Values{"promotion": "no", "tsNotificationForms": []any{"none"}, "seoAcceptance": "no", "riskAcceptance": "no", "securityAcceptance": "no", "gatepayContractChange": "not_involved"}
	out := Output{BaseValues: Values{"promotion": "no"}, DraftValues: Values{"securityAcceptance": "yes"}, SuggestionVersion: 1, AISuggestions: map[string]Suggestion{"promotion": {Value: "yes"}}}
	step := Step{InputSnapshot: Snapshot{AIEnabled: map[string]bool{"promotion": true}, ResolvedFormSchema: fields}}
	r := Runtime{ReadCollaboration: func() (Values, error) { return current, nil }, WriteCollaboration: func(values Values) error {
		if values["securityAcceptance"] != "no" || values["promotion"] != "yes" {
			t.Fatalf("draft leaked into domain write: %v", values)
		}
		current = values
		return nil
	}}
	if err := r.adoptFormValues(schema, &step, &out, AdoptFormRequest{ExpectedSuggestionVersion: 1, FieldKeys: []string{"promotion"}}); err != nil {
		t.Fatal(err)
	}
}

func TestBulkAdoptValidatesAllFieldsBeforeWriting(t *testing.T) {
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}, {Key: "description"}}}
	fields, err := ResolveFields(schema)
	if err != nil {
		t.Fatal(err)
	}
	out := Output{SuggestionVersion: 1, AISuggestions: map[string]Suggestion{"title": {Value: "valid"}, "description": {Value: ""}}}
	step := Step{InputSnapshot: Snapshot{AIEnabled: map[string]bool{"title": true, "description": true}, ResolvedFormSchema: fields}}
	r := Runtime{ReadValues: func() (Values, error) { t.Fatal("invalid batch must fail before domain reads"); return nil, nil }, WriteValues: func(Values) error { t.Fatal("partial adoption"); return nil }}
	if err := r.adoptFormValues(schema, &step, &out, AdoptFormRequest{ExpectedSuggestionVersion: 1, FieldKeys: []string{"title", "description"}}); err == nil {
		t.Fatal("accepted invalid batch")
	}
}

func TestAdoptRequestContract(t *testing.T) {
	var req AdoptFormRequest
	decoder := json.NewDecoder(strings.NewReader(`{"expectedInputRevision":3,"expectedSuggestionVersion":7,"fieldKeys":["title"]}`))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		t.Fatal(err)
	}
	if req.ExpectedInputRevision != 3 || req.ExpectedSuggestionVersion != 7 || len(req.FieldKeys) != 1 || req.FieldKeys[0] != "title" {
		t.Fatalf("bad contract: %+v", req)
	}
	decoder = json.NewDecoder(strings.NewReader(`{"fieldKeys":["title"],"draftValues":{"title":"untrusted"}}`))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) == nil {
		t.Fatal("client draft must not be accepted by adoption contract")
	}
}
