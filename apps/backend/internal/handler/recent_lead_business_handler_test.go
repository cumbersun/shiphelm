package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type recentLeadBusinessRequirementsModelStub struct {
	model.RequirementsModel
	creatorID string
	spaceID   string
	selection model.RecentRequirementSelection
}

func (m *recentLeadBusinessRequirementsModelStub) FindRecentRequirementSelectionByCreatorAndSpace(_ context.Context, creatorID, spaceID string) (model.RecentRequirementSelection, error) {
	m.creatorID = creatorID
	m.spaceID = spaceID
	return m.selection, nil
}

func TestGetRecentRequirementLeadBusinessHandler(t *testing.T) {
	t.Parallel()

	stub := &recentLeadBusinessRequirementsModelStub{selection: model.RecentRequirementSelection{
		LeadBusinessID: "biz-123",
		ProjectID:      "project-456",
		ProjectName:    "历史项目",
	}}
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			RequirementsModel: stub,
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/user/recent-selections?spaceId=space-1", nil)
	req.Header.Set("x-user-id", " user-9 ")
	rec := httptest.NewRecorder()

	GetRecentRequirementLeadBusinessHandler(svcCtx).ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if stub.creatorID != "user-9" || stub.spaceID != "space-1" {
		t.Fatalf("unexpected stub args: creator=%q space=%q", stub.creatorID, stub.spaceID)
	}
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    struct {
			LeadBusinessID string `json:"leadBusinessId"`
			ProjectID      string `json:"projectId"`
			ProjectName    string `json:"projectName"`
		} `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Code != 200 || resp.Message != "success" ||
		resp.Data.LeadBusinessID != "biz-123" ||
		resp.Data.ProjectID != "project-456" ||
		resp.Data.ProjectName != "历史项目" {
		t.Fatalf("unexpected response: %#v", resp)
	}
}
