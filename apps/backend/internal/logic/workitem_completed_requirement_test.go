package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestPatchUnfinishedTaskInCompletedRequirement(t *testing.T) {
	for _, from := range []string{"pending", "in_progress"} {
		for _, to := range []string{"pending", "in_progress", "completed"} {
			t.Run(from+"_to_"+to, func(t *testing.T) {
				completedAt := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
				requirement := &model.Requirements{Id: "req-1", Status: "DONE", CompletedAt: sql.NullTime{Time: completedAt, Valid: true}}
				row := &model.WorkItems{Id: "task-1", RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement", Status: from}
				store := &patchScheduleWorkItemStore{row: row}
				service := NewWorkItemService(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
					WorkItemsModel:    store,
					RequirementsModel: &fakeRequirementsModel{store: map[string]*model.Requirements{"req-1": requirement}},
					// Any attempt to synchronize the completed node fails: this operation
					// must only finish the task, not restart lifecycle or review processing.
					RequirementNodesModel: &fakeRequirementNodesModel{},
				}})
				updated, err := service.patchRow(row.Id, &types.PatchWorkItemRequest{Status: &to})
				if err != nil {
					t.Fatalf("unfinished task should remain operable after requirement completion: %v", err)
				}
				if updated.Status != to || row.Status != to {
					t.Fatalf("returned/persisted status=%s/%s, want %s", updated.Status, row.Status, to)
				}
				if row.CompletedAt.Valid != (to == "completed") || (to == "in_progress" && !row.StartedAt.Valid) {
					t.Fatalf("incorrect lifecycle timestamps: %+v", row)
				}
				if requirement.Status != "DONE" || !requirement.CompletedAt.Time.Equal(completedAt) {
					t.Fatalf("task patch changed the completed requirement: %+v", requirement)
				}
			})
		}
	}
}

func TestPatchCompletedRequirementKeepsOtherMutationsFrozen(t *testing.T) {
	completed, progress, invalid, title := "completed", "in_progress", "invalid", "changed"
	for _, tc := range []struct {
		name, requirementStatus, taskStatus, workItemType string
		patch                                             types.PatchWorkItemRequest
		want                                              error
	}{
		{"completed task cannot reopen", "DONE", "completed", "requirement", types.PatchWorkItemRequest{Status: &progress}, ErrRequirementCompleted},
		{"terminated stays frozen", "TERMINATED", "pending", "requirement", types.PatchWorkItemRequest{Status: &completed}, ErrRequirementTerminated},
		{"review remains system managed", "DONE", "pending", "review", types.PatchWorkItemRequest{Status: &completed}, ErrRequirementCompleted},
		{"title stays frozen", "DONE", "pending", "requirement", types.PatchWorkItemRequest{Title: &title}, ErrRequirementCompleted},
		{"mixed patch stays frozen", "DONE", "pending", "requirement", types.PatchWorkItemRequest{Status: &completed, Title: &title}, ErrRequirementCompleted},
		{"invalid status rejected", "DONE", "pending", "requirement", types.PatchWorkItemRequest{Status: &invalid}, ErrRequirementCompleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &model.WorkItems{Id: "task-1", RequirementId: "req-1", WorkItemType: tc.workItemType, Status: tc.taskStatus}
			service := NewWorkItemService(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
				WorkItemsModel:    &patchScheduleWorkItemStore{row: row},
				RequirementsModel: &fakeRequirementsModel{store: map[string]*model.Requirements{"req-1": {Id: "req-1", Status: tc.requirementStatus}}},
			}})
			if _, err := service.patchRow(row.Id, &tc.patch); !errors.Is(err, tc.want) {
				t.Fatalf("error=%v, want %v", err, tc.want)
			}
			if row.Status != tc.taskStatus || row.Title != "" {
				t.Fatalf("rejected patch changed stored task: %+v", row)
			}
		})
	}
}
