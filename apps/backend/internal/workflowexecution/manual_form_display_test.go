package workflowexecution

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestManualCompletionDisplaysSavedRequirementFields(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	r.DB.Config.NowFunc = func() time.Time { return time.Now().UTC() }
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "info_review_complexity"}, {Key: "info_review_requirement_type"}, {Key: "info_review_client_types"}, {Key: "info_review_sites"}}}
	graph := Graph{Nodes: []Node{{ID: "basic", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: schema}}}
	r.Publication.Graph, _ = json.Marshal(graph)
	fields, err := ResolveFields(schema)
	if err != nil {
		t.Fatal(err)
	}
	old := Values{"info_review_complexity": "", "info_review_requirement_type": "", "info_review_client_types": []any{}, "info_review_sites": []any{}}
	current := old
	r.ReadValues = func() (Values, error) { return current, nil }
	r.WriteValues = func(v Values) error { current = v; return nil }
	r.CompleteManualTask = func() error { r.TaskStatus = "completed"; return nil }
	instance := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "ACTIVE", StateVersion: 1}
	step := Step{ID: uuid.NewString(), InstanceID: instance.ID, NodeKey: "basic", Status: "READY", InputRevision: 1, InputSnapshot: Snapshot{InitializedRevision: 1, ResolvedFormSchema: fields}}
	output := Output{ID: uuid.NewString(), StepID: step.ID, OutputID: "form", DraftVersion: 1, BaseValues: old, DraftValues: old}
	for _, row := range []any{&instance, &step, &output} {
		if err := r.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	want := Values{"info_review_complexity": "L2", "info_review_requirement_type": "平台配置/研发基建/统一化", "info_review_client_types": []any{"web", "BE"}, "info_review_sites": []any{"MAIN"}}
	for _, complexity := range []string{"L2", "L3"} {
		want["info_review_complexity"] = complexity
		view, err := r.ManualCompletionView()
		if err != nil {
			t.Fatal(err)
		}
		_, err = r.CompleteManually(ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: r.Publication.ID, BaseHash: view["baseHash"].(string), Values: map[string]Values{"basic": want}})
		if err != nil {
			t.Fatal(err)
		}
		detail, err := r.Detail(instance.ID, step.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(detail["requirementFormValues"], want) {
			t.Fatalf("saved manual fields not displayed: got %#v want %#v", detail["requirementFormValues"], want)
		}
		var stored Output
		if err := r.DB.First(&stored, "id=?", output.ID).Error; err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(stored.DraftValues, old) || stored.DraftVersion != 1 {
			t.Fatal("historical output overwritten")
		}
	}
	// Another entry point updates the requirement without a new manual submission.
	current = Values{"info_review_complexity": "L4", "info_review_requirement_type": "其它", "info_review_client_types": []any{"APP"}, "info_review_sites": []any{"AU"}}
	detail, err := r.Detail(instance.ID, step.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(detail["requirementFormValues"], current) {
		t.Fatalf("external edits not displayed: got %#v want %#v", detail["requirementFormValues"], current)
	}
	// Viewing a closed requirement uses a separate read-only dependency.
	r.ReadDisplayValues = func() (Values, error) { return current, nil }
	r.ReadValues = func() (Values, error) { return nil, errors.New("requirement frozen") }
	detail, err = r.Detail(instance.ID, step.ID)
	if err != nil || !reflect.DeepEqual(detail["requirementFormValues"], current) {
		t.Fatalf("read-only display blocked by mutation guard: %v %v", detail, err)
	}
	failure := errors.New("requirement read failed")
	r.ReadDisplayValues = func() (Values, error) { return nil, failure }
	if _, err = r.Detail(instance.ID, step.ID); !errors.Is(err, failure) {
		t.Fatalf("read failure must not silently return stale audit values: %v", err)
	}
	r.ReadDisplayValues = func() (Values, error) { return current, nil }
	for _, status := range []string{"ACTIVE", "SUPERSEDED"} {
		if err := r.DB.Model(&Instance{}).Where("id=?", instance.ID).Update("status", status).Error; err != nil {
			t.Fatal(err)
		}
		detail, err := r.Detail(instance.ID, step.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(detail["requirementFormValues"], current) {
			t.Fatalf("%s did not display requirement values", status)
		}
	}
}

func TestManualFormDisplayDoesNotLeakIntoOtherRoundsOrTasks(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	r.DB.Config.NowFunc = func() time.Time { return time.Now().UTC() }
	r.TaskStatus = "completed"
	instance := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "CANCELLED", RoundNo: 2}
	if err := r.DB.Create(&instance).Error; err != nil {
		t.Fatal(err)
	}
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "title"}}}

	node := Node{Outputs: []OutputDeclaration{{Type: "FORM"}}, OutputSchema: schema}
	for _, record := range []manualCompletion{
		{WorkItemID: r.TaskID, PublicationID: r.Publication.ID, CreatedAt: instance.CreatedAt.Add(-time.Hour)},
		{WorkItemID: uuid.NewString(), PublicationID: r.Publication.ID},
		{WorkItemID: r.TaskID, PublicationID: uuid.NewString()},
	} {
		record.ID = uuid.NewString()
		record.Snapshot = Values{"values": map[string]Values{"basic": {"title": "旧标题"}}}
		if err := r.DB.Create(&record).Error; err != nil {
			t.Fatal(err)
		}
	}
	values, err := r.closedFormSource(&instance, node, r.readDisplayValues)
	if err != nil || values != nil {
		t.Fatalf("unrelated submission leaked: %v %v", values, err)
	}
	newer := instance
	newer.ID, newer.RoundNo = uuid.NewString(), 3
	if err := r.DB.Create(&newer).Error; err != nil {
		t.Fatal(err)
	}
	values, err = r.closedFormSource(&instance, node, r.readDisplayValues)
	if err != nil || values != nil {
		t.Fatalf("historical cancelled round overridden: %v %v", values, err)
	}
}

func TestClosedFormReadsUninitializedAndNormallyCompleted(t *testing.T) {
	for _, status := range []string{"CANCELLED", "COMPLETED"} {
		t.Run(status, func(t *testing.T) {
			r, _ := collaborationPolicyRuntime(t, false)
			r.TaskStatus = "completed"
			schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "info_review_complexity"}}}
			r.Publication.Graph, _ = json.Marshal(Graph{Nodes: []Node{{ID: "basic", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: schema}}})
			i := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: status}
			s := Step{ID: uuid.NewString(), InstanceID: i.ID, NodeKey: "basic", InputRevision: 1, Status: "LOCKED"}
			for _, row := range []any{&i, &s} {
				if err := r.DB.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			want := Values{"info_review_complexity": "L3"}
			r.ReadDisplayValues = func() (Values, error) { return want, nil }
			detail, err := r.Detail(i.ID, s.ID)
			if err != nil || !reflect.DeepEqual(detail["requirementFormValues"], want) || reflect.ValueOf(detail["resolvedFormSchema"]).Len() != 1 || detail["initialized"] != false {
				t.Fatalf("missing read-only form: %v, %v", detail, err)
			}
		})
	}
}

func TestCompletionWithoutInstanceReturnsCurrentFields(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "info_review_complexity"}}}
	r.Publication.Graph, _ = json.Marshal(Graph{Nodes: []Node{{ID: "basic", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: schema}}})
	current := Values{"info_review_complexity": "L2"}
	r.ReadValues = func() (Values, error) { return current, nil }
	r.WriteValues = func(v Values) error { current = v; return nil }
	r.CompleteManualTask = func() error { r.TaskStatus = "completed"; return nil }
	view, err := r.ManualCompletionView()
	if err != nil {
		t.Fatal(err)
	}
	_, err = r.CompleteManually(ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: r.Publication.ID, BaseHash: view["baseHash"].(string), Values: map[string]Values{"basic": current}})
	if err != nil {
		t.Fatal(err)
	}
	current = Values{"info_review_complexity": "L4", "unpublished": "invisible"}
	r.ReadDisplayValues = func() (Values, error) { return current, nil }
	forms, err := r.ConfiguredForms()
	if err != nil || len(forms) != 1 || forms[0].ID != "basic" || !reflect.DeepEqual(forms[0].Values, Values{"info_review_complexity": "L4"}) {
		t.Fatalf("forms: %#v, err: %v", forms, err)
	}
	if i, err := r.Latest(); err != nil || i != nil {
		t.Fatalf("read created instance: %v, %v", i, err)
	}
}

func TestConfiguredFormIsLiveWithoutExecutionOrReceipt(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	schema := Schema{Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []Field{{Key: "info_review_sites"}, {Key: "info_review_complexity"}}}
	a := Node{ID: "a", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: schema}
	b := a
	b.ID = "b"
	r.Publication.Graph, _ = json.Marshal(map[string]any{"nodes": []Node{a, b}, "edges": []map[string]string{{"source": "a", "target": "b"}}})
	current := Values{"info_review_sites": []any{"MAIN"}, "info_review_complexity": "L2", "info_review_client_types": []any{"web"}}
	r.ReadDisplayValues = func() (Values, error) { return current, nil }
	for _, status := range []string{"pending", "in_progress", "completed"} {
		r.TaskStatus = status
		forms, err := r.ConfiguredForms()
		if err != nil || len(forms) != 2 {
			t.Fatalf("%s: expected two configured forms before any execution: %#v %v", status, forms, err)
		}
		for _, g := range forms {
			if len(g.Fields) != 2 || g.Fields[0].FieldKey != "info_review_sites" || !reflect.DeepEqual(g.Values, Values{"info_review_sites": current["info_review_sites"], "info_review_complexity": current["info_review_complexity"]}) {
				t.Fatalf("wrong projection: %+v", g)
			}
		}
		current["info_review_sites"] = []any{}
		current["info_review_complexity"] = ""
	}
	r.TaskStatus = "in_progress"
	i := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "ACTIVE"}
	s := Step{ID: uuid.NewString(), InstanceID: i.ID, NodeKey: "a", InputRevision: 1, Status: "LOCKED"}
	for _, row := range []any{&i, &s} {
		if err := r.DB.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, state := range []string{"LOCKED", "READY", "CONFIRMED"} {
		if err := r.DB.Model(&s).Update("status", state).Error; err != nil {
			t.Fatal(err)
		}
		detail, err := r.Detail(i.ID, s.ID)
		if err != nil || !reflect.DeepEqual(detail["requirementFormValues"], Values{"info_review_sites": []any{}, "info_review_complexity": ""}) {
			t.Fatalf("%s: %#v, %v", state, detail, err)
		}
	}
}
