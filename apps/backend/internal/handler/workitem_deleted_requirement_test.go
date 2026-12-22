package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type workItemParentModel struct {
	model.RequirementsModel
	err error
}

func (m *workItemParentModel) FindOne(context.Context, string) (*model.Requirements, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &model.Requirements{Id: "req-1"}, nil
}

type workItemEmptyList struct{ model.WorkItemsModel }

func (*workItemEmptyList) FindList(context.Context, model.WorkItemsFilter, int, int) ([]*model.WorkItems, error) {
	return []*model.WorkItems{}, nil
}
func (*workItemEmptyList) Count(context.Context, model.WorkItemsFilter) (int64, error) { return 0, nil }

func TestWorkItemListDeletedRequirement(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
	}{
		{"deleted parent", model.ErrNotFound, 404},
		{"database failure", errors.New("database unavailable"), 500},
		{"live parent empty list", nil, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &workItemParentModel{err: tc.err}, WorkItemsModel: &workItemEmptyList{}}}
			response := httptest.NewRecorder()
			ListWorkItemsHandler(service)(response, httptest.NewRequest(http.MethodGet, "/api/work-items?requirement_id=req-1&work_item_type=requirement", nil))
			if response.Code != tc.status {
				t.Fatalf("status = %d, expected %d: %s", response.Code, tc.status, response.Body.String())
			}
			if strings.Contains(response.Body.String(), "sql: no rows") {
				t.Fatalf("raw SQL error exposed: %s", response.Body.String())
			}
		})
	}
}
