package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type pagedWorkItemList struct{ model.WorkItemsModel }

func (*pagedWorkItemList) FindList(_ context.Context, _ model.WorkItemsFilter, offset, limit int) ([]*model.WorkItems, error) {
	items := make([]*model.WorkItems, 0, limit)
	for i := offset; i < 501 && i < offset+limit; i++ {
		items = append(items, &model.WorkItems{Id: fmt.Sprintf("task-%d", i), RequirementId: "req-1", RequirementNodeId: "node-1", WorkItemType: "requirement", Status: "completed"})
	}
	return items, nil
}

func (*pagedWorkItemList) Count(context.Context, model.WorkItemsFilter) (int64, error) {
	return 501, nil
}

type listLimitRequirementModel struct{ workItemParentModel }

func (*listLimitRequirementModel) FindByIDs(context.Context, []string) ([]*model.Requirements, error) {
	return []*model.Requirements{{Id: "req-1"}}, nil
}

type listLimitNodeModel struct{ model.RequirementNodesModel }

func (*listLimitNodeModel) FindByIDs(context.Context, []string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{{Id: "node-1"}}, nil
}

func TestWorkItemListLimitContract(t *testing.T) {
	for _, tc := range []struct{ limit, offset, want int }{
		{100, 0, 100}, {101, 0, 101}, {500, 0, 500}, {500, 500, 1}, {0, 0, 20}, {-1, 0, 20}, {501, 0, 20},
	} {
		t.Run(fmt.Sprintf("limit_%d_offset_%d", tc.limit, tc.offset), func(t *testing.T) {
			service := &svc.ServiceContext{ModelStores: svc.ModelStores{
				RequirementsModel: &listLimitRequirementModel{}, RequirementNodesModel: &listLimitNodeModel{}, WorkItemsModel: &pagedWorkItemList{},
			}}
			response := httptest.NewRecorder()
			url := fmt.Sprintf("/api/work-items?requirement_id=req-1&work_item_type=requirement&limit=%d&offset=%d", tc.limit, tc.offset)
			ListWorkItemsHandler(service)(response, httptest.NewRequest(http.MethodGet, url, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			var body struct {
				Data types.ListWorkItemsResponse `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Data.Items) != tc.want || body.Data.Total != 501 || body.Data.Offset != tc.offset {
				t.Fatalf("items=%d total=%d offset=%d; want items=%d total=501 offset=%d", len(body.Data.Items), body.Data.Total, body.Data.Offset, tc.want, tc.offset)
			}
			if tc.limit == 500 && (body.Data.Limit != 500 || body.Data.Items[tc.want-1].Id != fmt.Sprintf("task-%d", tc.offset+tc.want-1)) {
				t.Fatalf("500-item request lost its limit or final task: %+v", body.Data)
			}
		})
	}
}
