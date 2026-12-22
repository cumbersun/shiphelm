package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type activityNotifyRequirementsModel struct {
	model.RequirementsModel
	spaceByReq      map[string]string
	requirement     *model.Requirements
	spaceBatchCalls int
}

func (m *activityNotifyRequirementsModel) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	if m.requirement != nil && m.requirement.Id == id {
		return m.requirement, nil
	}
	return nil, model.ErrNotFound
}

func (m *activityNotifyRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, id string) (string, error) {
	if space, ok := m.spaceByReq[id]; ok {
		return space, nil
	}
	return "", errors.New("not found")
}

func (m *activityNotifyRequirementsModel) GetSpaceIDsByRequirementIDs(_ context.Context, ids []string) (map[string]string, error) {
	m.spaceBatchCalls++
	result := make(map[string]string, len(ids))
	for _, id := range ids {
		if space, ok := m.spaceByReq[id]; ok {
			result[id] = space
		}
	}
	return result, nil
}

type activityNotifyWorkItemsModel struct {
	model.WorkItemsModel
	item           *model.WorkItems
	findByIDsCalls int
}

func (m *activityNotifyWorkItemsModel) FindOne(_ context.Context, id string) (*model.WorkItems, error) {
	if m.item != nil && m.item.Id == id {
		return m.item, nil
	}
	return nil, model.ErrNotFound
}

func (m *activityNotifyWorkItemsModel) FindByIDs(_ context.Context, ids []string) ([]*model.WorkItems, error) {
	m.findByIDsCalls++
	if m.item == nil {
		return nil, nil
	}
	for _, id := range ids {
		if m.item.Id == id {
			return []*model.WorkItems{m.item}, nil
		}
	}
	return nil, nil
}

type activityNotifyBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

func (m *activityNotifyBugsModel) FindOne(_ context.Context, id string) (*model.Bugs, error) {
	if m.bug != nil && m.bug.Id == id {
		return m.bug, nil
	}
	return nil, model.ErrNotFound
}

func newActivityNotifyLogic() *ActivityLogic {
	cfg := svc.ServiceContext{}
	cfg.Config.LarkNotify.BoardBaseURL = "https://gate-aicp-dev.gatexsecurity.com"
	return &ActivityLogic{ctx: context.Background(), svcCtx: &cfg}
}

func TestActivityNotifyEntityURL_Requirement(t *testing.T) {
	logic := newActivityNotifyLogic()
	logic.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{spaceByReq: map[string]string{
		"6489da2f-d8fa-4515-b0f3-a633c328b509": "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	}}

	got := logic.activityNotifyEntityURL(string(types.ActivityObjectTypeRequirement), "6489da2f-d8fa-4515-b0f3-a633c328b509")
	want := "https://gate-aicp-dev.gatexsecurity.com/project-space/requirements-v2?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc&viewId=requirements_system_mine_created&previewRequirementId=6489da2f-d8fa-4515-b0f3-a633c328b509"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityNotifyEntityURL_Task(t *testing.T) {
	logic := newActivityNotifyLogic()
	logic.svcCtx.WorkItemsModel = &activityNotifyWorkItemsModel{item: &model.WorkItems{
		Id:            "1a94484a-3eb2-4581-bc46-558a281c21a1",
		RequirementId: "6489da2f-d8fa-4515-b0f3-a633c328b509",
	}}
	logic.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{spaceByReq: map[string]string{
		"6489da2f-d8fa-4515-b0f3-a633c328b509": "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	}}

	got := logic.activityNotifyEntityURL(string(types.ActivityObjectTypeTask), "1a94484a-3eb2-4581-bc46-558a281c21a1")
	want := "https://gate-aicp-dev.gatexsecurity.com/project-space/requirements-v2?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc&viewId=requirements_system_mine_created&previewRequirementId=6489da2f-d8fa-4515-b0f3-a633c328b509&workItemId=1a94484a-3eb2-4581-bc46-558a281c21a1"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityNotifyEntityURL_Bug(t *testing.T) {
	logic := newActivityNotifyLogic()
	logic.svcCtx.BugsModel = &activityNotifyBugsModel{bug: &model.Bugs{
		Id:            "bug-1",
		RequirementId: sql.NullString{String: "6489da2f-d8fa-4515-b0f3-a633c328b509", Valid: true},
	}}
	logic.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{spaceByReq: map[string]string{
		"6489da2f-d8fa-4515-b0f3-a633c328b509": "6c6c376f-d0c1-49e3-a708-64c7b11f43fc",
	}}

	got := logic.activityNotifyEntityURL(string(types.ActivityObjectTypeBug), "bug-1")
	want := "https://gate-aicp-dev.gatexsecurity.com/project-space/bugs/bug-1?spaceId=6c6c376f-d0c1-49e3-a708-64c7b11f43fc"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestActivityNotifyEntityDisplay_UsesBusinessTitles(t *testing.T) {
	logic := newActivityNotifyLogic()
	logic.svcCtx.RequirementsModel = &activityNotifyRequirementsModel{requirement: &model.Requirements{
		Id: "req-1", RequirementNo: "REQ-101", Title: "需求真实标题",
	}}
	logic.svcCtx.WorkItemsModel = &activityNotifyWorkItemsModel{item: &model.WorkItems{
		Id: "task-1", Title: "任务真实标题",
	}}
	logic.svcCtx.BugsModel = &activityNotifyBugsModel{bug: &model.Bugs{
		Id: "bug-1", BugNo: "BUG-101", Title: "Bug 真实标题",
	}}

	for _, test := range []struct {
		name, objectType, objectID, wantTitle, wantNo string
	}{
		{"requirement", string(types.ActivityObjectTypeRequirement), "req-1", "需求真实标题", "REQ-101"},
		{"task", string(types.ActivityObjectTypeTask), "task-1", "任务真实标题", ""},
		{"bug", string(types.ActivityObjectTypeBug), "bug-1", "Bug 真实标题", "BUG-101"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := logic.activityNotifyEntityDisplay(test.objectType, test.objectID)
			if got.Title != test.wantTitle || got.No != test.wantNo {
				t.Fatalf("display = %#v, want title=%q no=%q", got, test.wantTitle, test.wantNo)
			}
		})
	}
}

func TestActivityNotifyEntityDisplay_FallsBackToObjectType(t *testing.T) {
	logic := &ActivityLogic{}
	got := logic.activityNotifyEntityDisplay(string(types.ActivityObjectTypeRequirement), "req-1")
	if got.Title != "requirement" || got.No != "" {
		t.Fatalf("display = %#v", got)
	}
}

func TestActivityNotifyEntityURL_NoServiceContext(t *testing.T) {
	logic := &ActivityLogic{}
	if got := logic.activityNotifyEntityURL(string(types.ActivityObjectTypeRequirement), "req-1"); got != "" {
		t.Fatalf("got %q", got)
	}
}
