package logic

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type cardCompletionRequirementStore struct {
	model.RequirementsModel
	row model.Requirements
}

func (s *cardCompletionRequirementStore) FindOne(context.Context, string) (*model.Requirements, error) {
	row := s.row
	return &row, nil
}
func (s *cardCompletionRequirementStore) Update(_ context.Context, row *model.Requirements) error {
	s.row = *row
	return nil
}

type cardCompletionNodeStore struct {
	replacementTaskNodes
	saved *model.RequirementNodes
}

func (s *cardCompletionNodeStore) UpdateRuntimeFields(_ context.Context, row *model.RequirementNodes) error {
	snapshot := *row
	s.saved = &snapshot
	return nil
}

func TestPatchRequirementCardCompletionTime(t *testing.T) {
	done, skipped := types.LifecycleCardStatusDone, types.LifecycleCardStatusSkipped
	schedules := []types.LifecycleCardScheduleWriteRequest{{AssigneeUserID: "new-member"}}
	for _, tc := range []struct {
		name, previous string
		completed      bool
		patch          types.LifecyclePatchRequirementCardRequest
		preserve       bool
	}{
		{"member addition synchronizes schedules", "done", true, types.LifecyclePatchRequirementCardRequest{Schedules: schedules}, true},
		{"metadata patch on completed node", "done", true, types.LifecyclePatchRequirementCardRequest{}, true},
		{"repeated done status", "done", true, types.LifecyclePatchRequirementCardRequest{Status: &done}, true},
		{"schedule patch on skipped node", "skipped", true, types.LifecyclePatchRequirementCardRequest{Schedules: schedules}, true},
		{"first completion", "active", false, types.LifecyclePatchRequirementCardRequest{Status: &done}, false},
		{"complete again after reopening", "active", true, types.LifecyclePatchRequirementCardRequest{Status: &done}, false},
		{"skip previously completed node", "done", true, types.LifecyclePatchRequirementCardRequest{Status: &skipped}, false},
		{"backfill missing completion time", "done", false, types.LifecyclePatchRequirementCardRequest{Schedules: schedules}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := time.Now().Add(-time.Hour).Truncate(time.Second)
			taskCreated := original.Add(time.Minute)
			node := &model.RequirementNodes{Id: "node-dev", RequirementId: "req-1", RequirementPhaseId: "phase-dev", NodeCode: "dev", Title: "开发", Status: tc.previous, Extra: "{}", StartedAt: sql.NullTime{Time: original.Add(-time.Hour), Valid: true}, CompletedAt: sql.NullTime{Time: original, Valid: tc.completed}}
			requirements := &cardCompletionRequirementStore{row: model.Requirements{Id: "req-1", Status: "ACTIVE", Extra: `{"lifecycle":{"cards":{"dev":{"status":"` + tc.previous + `"},"test":{"status":"pending"}}}}`}}
			nodes := &cardCompletionNodeStore{replacementTaskNodes: replacementTaskNodes{rows: map[string][]*model.RequirementNodes{"req-1": {node}}}}
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: requirements, RequirementNodesModel: nodes,
				RequirementPhasesModel: &replacementTaskPhases{rows: map[string][]*model.RequirementPhases{"req-1": {{Id: "phase-dev", RequirementId: "req-1", PhaseCode: "DEV"}}}},
			}}
			ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
			logic := NewLifecycleAPILogic(ctx, service)
			callbacks := []func(*LifecycleAPILogic){}
			logic.afterCommit = &callbacks
			before := time.Now()
			out, err := logic.PatchRequirementCard("req-1", "dev", &tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			if out == nil || nodes.saved == nil {
				t.Fatal("patch did not persist and return the requirement")
			}
			saved := nodes.saved
			if tc.preserve {
				if !saved.CompletedAt.Valid || !saved.CompletedAt.Time.Equal(original) {
					t.Fatalf("completion changed from %v to %v", original, saved.CompletedAt)
				}
				if tc.previous == "done" && !taskCreated.After(saved.CompletedAt.Time) {
					t.Fatal("member-generated task no longer qualifies for the post-completion warning")
				}
			} else if !saved.CompletedAt.Valid || saved.CompletedAt.Time.Before(before) {
				t.Fatalf("new completion time was not recorded: %+v", saved.CompletedAt)
			}
			if len(tc.patch.Schedules) > 0 && saved.AssigneeUserId.String != "new-member" {
				t.Fatalf("member schedule was not persisted: %+v", saved.AssigneeUserId)
			}
		})
	}
}
