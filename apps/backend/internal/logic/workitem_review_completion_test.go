package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestReviewTaskCompletionDefaults(t *testing.T) {
	for _, tc := range []struct {
		name, status, itemType, kind, subtype, previous, want string
	}{
		{"empty", "completed", "requirement", "operation", "review", "", "passed"},
		{"failed", "completed", "requirement", "operation", "review", "failed", "failed"},
		{"passed", "completed", "requirement", "operation", "review", "passed", "passed"},
		{"cancel completion", "pending", "requirement", "operation", "review", "passed", "passed"},
		{"start task", "in_progress", "requirement", "operation", "review", "", ""},
		{"ordinary task", "completed", "requirement", "operation", "default", "", ""},
		{"release task", "completed", "requirement", "operation", "release", "", ""},
		{"artifact task", "completed", "requirement", "artifact", "review", "", ""},
		{"system review", "completed", "review", "operation", "review", "", ""},
		{"bug task", "completed", "bug", "operation", "review", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wi := &model.WorkItems{WorkItemType: tc.itemType,
				TaskKind:     sql.NullString{String: tc.kind, Valid: true},
				TaskSubType:  sql.NullString{String: tc.subtype, Valid: true},
				ReviewResult: sql.NullString{String: tc.previous, Valid: tc.previous != ""}, Status: tc.status}
			if err := applyWorkItemReviewResultPatch(wi, &types.PatchWorkItemRequest{Status: &tc.status}); err != nil {
				t.Fatal(err)
			}
			if wi.ReviewResult.String != tc.want || wi.ReviewResult.Valid != (tc.want != "") {
				t.Fatalf("review result = %+v, want %q", wi.ReviewResult, tc.want)
			}
		})
	}
}

type completionReviewStore struct {
	model.WorkItemsModel
	row     model.WorkItems
	saveErr error
}

func (s *completionReviewStore) FindOne(context.Context, string) (*model.WorkItems, error) {
	row := s.row
	return &row, nil
}

func (s *completionReviewStore) UpdateRuntimeFields(_ context.Context, row *model.WorkItems) error {
	if s.saveErr != nil {
		return s.saveErr
	}
	s.row = *row
	return nil
}

type completionReviewNodes struct{ model.RequirementNodesModel }

func (completionReviewNodes) FindOne(context.Context, string) (*model.RequirementNodes, error) {
	return nil, model.ErrNotFound
}

func TestReviewTaskCompletionPatchPersistsAndReturnsResult(t *testing.T) {
	for _, previous := range []string{"", "failed", "passed"} {
		t.Run("previous="+previous, func(t *testing.T) {
			store := &completionReviewStore{row: model.WorkItems{Id: "review-task", Status: "pending", WorkItemType: "requirement",
				TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true},
				ReviewResult: sql.NullString{String: previous, Valid: previous != ""}}}
			service := NewWorkItemService(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{
				WorkItemsModel: store, RequirementNodesModel: completionReviewNodes{},
			}})
			status := "completed"
			response, err := service.Patch("review-task", &types.PatchWorkItemRequest{Status: &status})
			if err != nil {
				t.Fatal(err)
			}
			want := previous
			if want == "" {
				want = "passed"
			}
			if store.row.Status != "completed" || !store.row.CompletedAt.Valid || store.row.ReviewResult.String != want || !store.row.ReviewResult.Valid {
				t.Fatalf("saved row = %+v", store.row)
			}
			body, err := json.Marshal(response)
			if err != nil {
				t.Fatal(err)
			}
			var actual struct {
				Status       string `json:"status"`
				ReviewResult string `json:"reviewResult"`
			}
			if err := json.Unmarshal(body, &actual); err != nil {
				t.Fatal(err)
			}
			if actual.Status != "completed" || actual.ReviewResult != want {
				t.Fatalf("response = %s", body)
			}
		})
	}
}

func TestReviewTaskCompletionSaveFailure(t *testing.T) {
	saveErr := errors.New("save failed")
	store := &completionReviewStore{saveErr: saveErr, row: model.WorkItems{Id: "review-task", Status: "pending", WorkItemType: "requirement",
		TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "review", Valid: true}}}
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{WorkItemsModel: store}})
	status := "completed"
	response, err := service.Patch("review-task", &types.PatchWorkItemRequest{Status: &status})
	if !errors.Is(err, saveErr) || response != nil {
		t.Fatalf("response=%+v, err=%v", response, err)
	}
	if store.row.Status != "pending" || store.row.ReviewResult.Valid {
		t.Fatalf("failed save changed stored row: %+v", store.row)
	}
}
