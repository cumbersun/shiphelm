package workflowexecution

import (
	"github.com/google/uuid"
	"testing"
)

func TestManualCompletionCanReprocessConfirmedNode(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	instance := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "ACTIVE", StateVersion: 1}
	step := Step{ID: uuid.NewString(), InstanceID: instance.ID, NodeKey: "roles", Status: "CONFIRMED", StateVersion: 1, InputRevision: 3, InputSnapshot: Snapshot{InitializedRevision: 3}}
	if err := r.DB.Create(&instance).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB.Create(&step).Error; err != nil {
		t.Fatal(err)
	}
	view, err := r.ManualCompletionView()
	if err != nil {
		t.Fatal(err)
	}
	groups := view["groups"].([]ManualCompletionGroup)
	_, err = r.CompleteManually(ManualCompletionRequest{IdempotencyKey: uuid.NewString(), PublicationID: r.Publication.ID, BaseHash: view["baseHash"].(string), Values: map[string]Values{"roles": groups[0].Values}})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.DB.First(&instance, "id=?", instance.ID).Error; err != nil {
		t.Fatal(err)
	}
	r.TaskStatus = "completed"
	reopened := false
	r.ReopenTask = func() error { reopened = true; return nil }
	_, err = r.Reprocess(instance.ID, step.ID, ReprocessRequest{ExpectedInstanceVersion: instance.StateVersion, ExpectedStepVersion: step.StateVersion})
	if err != nil {
		t.Fatal(err)
	}
	if !reopened {
		t.Fatal("task was not reopened")
	}
	if err = r.DB.First(&step, "id=?", step.ID).Error; err != nil {
		t.Fatal(err)
	}
	if step.Status != "READY" || step.InputRevision != 3 || step.InputSnapshot.InitializedRevision != 3 {
		t.Fatalf("step reset destructively: %+v", step)
	}
}

func TestClosedTaskCanReprocessNode(t *testing.T) {
	for _, status := range []string{"completed", "cancelled", "skipped"} {
		for _, stepStatus := range []string{"CONFIRMED", "READY"} {
			t.Run(status+"/"+stepStatus, func(t *testing.T) {
				r, _ := collaborationPolicyRuntime(t, false)
				r.TaskStatus = status
				instance := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "CANCELLED", StateVersion: 1}
				step := Step{ID: uuid.NewString(), InstanceID: instance.ID, NodeKey: "roles", Status: stepStatus, StateVersion: 1, InputRevision: 3, InputSnapshot: Snapshot{InitializedRevision: 3}}
				output := Output{ID: uuid.NewString(), StepID: step.ID, OutputID: "form", DraftVersion: 7, DraftValues: Values{"title": "保留产物"}}
				for _, row := range []any{&instance, &step, &output} {
					if err := r.DB.Create(row).Error; err != nil {
						t.Fatal(err)
					}
				}
				reopened := false
				r.ReopenTask = func() error { reopened = true; return nil }
				if _, err := r.Reprocess(instance.ID, step.ID, ReprocessRequest{ExpectedInstanceVersion: 1, ExpectedStepVersion: 1}); err != nil {
					t.Fatal(err)
				}
				if !reopened {
					t.Fatal("task not reopened")
				}
				if err := r.DB.First(&instance, "id=?", instance.ID).Error; err != nil {
					t.Fatal(err)
				}
				if instance.Status != "ACTIVE" || instance.CurrentStepID == nil || *instance.CurrentStepID != step.ID {
					t.Fatal(instance)
				}
				if err := r.DB.First(&step, "id=?", step.ID).Error; err != nil {
					t.Fatal(err)
				}
				if step.Status != "READY" || step.InputRevision != 3 || step.InputSnapshot.InitializedRevision != 3 {
					t.Fatal(step)
				}
				if err := r.DB.First(&output, "id=?", output.ID).Error; err != nil {
					t.Fatal(err)
				}
				if output.DraftVersion != 7 || output.DraftValues["title"] != "保留产物" {
					t.Fatal("output changed", output)
				}
			})
		}
	}
}

func TestHistoricalWorkflowStillCannotReprocess(t *testing.T) {
	r, _ := collaborationPolicyRuntime(t, false)
	instance := Instance{ID: uuid.NewString(), WorkItemID: r.TaskID, PublicationID: r.Publication.ID, Status: "SUPERSEDED", StateVersion: 1}
	step := Step{ID: uuid.NewString(), InstanceID: instance.ID, NodeKey: "roles", Status: "CONFIRMED", StateVersion: 1}
	if err := r.DB.Create(&instance).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB.Create(&step).Error; err != nil {
		t.Fatal(err)
	}
	r.ReopenTask = func() error { t.Fatal("historical task reopened"); return nil }
	if _, err := r.Reprocess(instance.ID, step.ID, ReprocessRequest{ExpectedInstanceVersion: 1, ExpectedStepVersion: 1}); err == nil {
		t.Fatal("historical instance accepted")
	}
}
