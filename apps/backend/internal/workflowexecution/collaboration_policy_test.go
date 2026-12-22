package workflowexecution

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/fieldwriter"
	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
)

func collaborationPolicyRuntime(t *testing.T, hidden bool) (*Runtime, *Values) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { sqlDB.Close() })
	if err = db.AutoMigrate(&Instance{}, &Step{}, &Output{}, &Confirmation{}, &manualCompletion{}); err != nil {
		t.Fatal(err)
	}
	schema := collaborationSchema(t)
	yes := true
	schema.Fields[5].AISuggestions = &yes
	graph, _ := json.Marshal(Graph{Nodes: []Node{{ID: "roles", Name: "角色协同", Type: "agent", Outputs: []OutputDeclaration{{ID: "form", Type: "FORM"}}, OutputSchema: schema}}})
	values := Values{"promotion": "no", "tsNotificationForms": []any{"none"}, "seoAcceptance": "no", "riskAcceptance": "no", "securityAcceptance": "no", "gatepayContractChange": "l2"}
	r := &Runtime{DB: db, HideGatePay: hidden, TaskID: uuid.NewString(), ActorID: uuid.NewString(), Publication: Publication{ID: uuid.NewString(), Graph: graph}, TaskStatus: "pending", ReadValues: func() (Values, error) { return Values{"title": "普通需求"}, nil }, ReadCollaboration: func() (Values, error) { return values, nil }, WriteCollaboration: func(v Values) error {
		if _, e := CollaborationValues(v); e != nil {
			return e
		}
		values = v
		return nil
	}, CompleteTask: func() error { return nil }, CompleteManualTask: func() error { return nil }}
	return r, &values
}
func TestManualCompletionGatePayBusinessPolicy(t *testing.T) {
	for _, hidden := range []bool{false, true} {
		t.Run(map[bool]string{true: "hidden", false: "visible"}[hidden], func(t *testing.T) {
			r, business := collaborationPolicyRuntime(t, hidden)
			view, err := r.ManualCompletionView()
			if err != nil {
				t.Fatal(err)
			}
			groups := view["groups"].([]ManualCompletionGroup)
			want := 6
			if hidden {
				want = 5
			}
			if len(groups[0].Fields) != want {
				t.Fatalf("visible fields=%d, want %d", len(groups[0].Fields), want)
			}
			v := groups[0].Values
			v["promotion"] = "yes"
			req := ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: r.Publication.ID, BaseHash: view["baseHash"].(string), Values: map[string]Values{"roles": v}}
			// A visibility policy change invalidates the displayed form before any write.
			r.HideGatePay = !hidden
			if _, err = r.CompleteManually(req); err == nil {
				t.Fatal("stale business policy accepted")
			}
			r.HideGatePay = hidden
			if _, err = r.CompleteManually(req); err != nil {
				t.Fatal(err)
			}
			gate := "l2"
			if hidden {
				gate = "not_involved"
			}
			if (*business)["gatepayContractChange"] != gate || (*business)["promotion"] != "yes" {
				t.Fatal(*business)
			}
		})
	}
}
func TestWorkflowGatePayPolicyAppliesToExistingInstance(t *testing.T) {
	r, business := collaborationPolicyRuntime(t, false)
	created, err := r.Create(uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	instance := created["instanceId"].(string)
	var step Step
	if err = r.DB.Where("instance_id=?", instance).First(&step).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = r.Init(instance, step.ID, 1); err != nil {
		t.Fatal(err)
	}
	var out Output
	if err = r.DB.Where("step_id=?", step.ID).First(&out).Error; err != nil {
		t.Fatal(err)
	}
	out.DraftValues["gatepayContractChange"] = "" // Old hidden required draft must not block saving/confirmation.
	out.AISuggestions = map[string]Suggestion{"gatepayContractChange": {Value: "l1"}, "promotion": {Value: "yes"}}
	if err = r.DB.Save(&out).Error; err != nil {
		t.Fatal(err)
	}
	r.HideGatePay = true
	detail, err := r.Detail(instance, step.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail["resolvedFormSchema"].([]fieldwriter.Writer)) != 5 {
		t.Fatal("existing snapshot exposes GatePay")
	}
	displayed := detail["outputs"].([]Output)[0]
	if _, exists := displayed.DraftValues["gatepayContractChange"]; exists {
		t.Fatal("hidden draft exposed")
	}
	if _, exists := displayed.AISuggestions["gatepayContractChange"]; exists {
		t.Fatal("hidden suggestion exposed")
	}
	if _, err = r.Patch(instance, step.ID, PatchRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 1, Changes: []Change{{Op: "SET", Key: "gatepayContractChange", Value: "l1"}}}); err == nil {
		t.Fatal("hidden field writable")
	}
	if _, err = r.AdoptForm(instance, step.ID, AdoptFormRequest{ExpectedInputRevision: 1, ExpectedSuggestionVersion: 1, FieldKeys: []string{"gatepayContractChange"}}); err == nil {
		t.Fatal("hidden field adoptable")
	}
	if _, err = r.AdoptForm(instance, step.ID, AdoptFormRequest{ExpectedInputRevision: 1, ExpectedSuggestionVersion: 1, FieldKeys: []string{"promotion"}}); err != nil {
		t.Fatal(err)
	}
	if (*business)["gatepayContractChange"] != "not_involved" {
		t.Fatal("hidden business value not normalized")
	}
	// Restoring a controlled business must restore the field even after a save hid it.
	r.HideGatePay = false
	restored, err := r.Detail(instance, step.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(restored["resolvedFormSchema"].([]fieldwriter.Writer)) != 6 {
		t.Fatal("GatePay not restored")
	}
	if restored["outputs"].([]Output)[0].DraftValues["gatepayContractChange"] != "not_involved" {
		t.Fatal("restored field lacks business value")
	}
	r.HideGatePay = true
	saved, err := r.SaveForm(instance, step.ID, SaveFormRequest{ExpectedInputRevision: 1, ExpectedDraftVersion: 2})
	if err != nil {
		t.Fatal(err)
	}
	detail, err = r.Detail(instance, step.ID)
	if err != nil {
		t.Fatal(err)
	}
	current := detail["step"].(*Step)
	_, snapshot, _, err := r.AIInput(instance, step.ID, 1, current.StateVersion)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.ResolvedFormSchema) != 5 || snapshot.AIEnabled["gatepayContractChange"] {
		t.Fatal("hidden field in AI input")
	}
	_, err = r.Confirm(instance, step.ID, ConfirmRequest{IdempotencyKey: uuid.NewString(), ExpectedInputRevision: 1, ExpectedInstanceVersion: detail["instanceVersion"].(int64), ExpectedStepVersion: current.StateVersion, DraftVersion: saved["draftVersion"].(int64)})
	if err != nil {
		t.Fatal(err)
	}
}
