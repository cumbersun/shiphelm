package handler

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func readScopeRequest(method, target string, vars map[string]string) *http.Request {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids":    []string{"space-1"},
		"authorized_business_ids": []string{"biz-1"},
	})
	req := httptest.NewRequest(method, target, nil)
	req = req.WithContext(ctx)
	if len(vars) > 0 {
		req = pathvar.WithVars(req, vars)
	}
	return req
}

type readScopeSpaceRepo struct {
	repo.SpaceRepository
	err error
}

func (r readScopeSpaceRepo) Get(context.Context, string) (repo.SpaceRecord, error) {
	if r.err != nil {
		return repo.SpaceRecord{}, r.err
	}
	return repo.SpaceRecord{ID: "space-other"}, nil
}

type readScopeProjectRepo struct{ repo.ProjectRepository }

func (readScopeProjectRepo) Get(context.Context, string) (repo.ProjectRecord, error) {
	return repo.ProjectRecord{ID: "project-1", SpaceID: "space-other"}, nil
}

type readScopeRequirements struct {
	model.RequirementsModel
	err error
}

func (m readScopeRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	if m.err != nil {
		return nil, m.err
	}
	return &model.Requirements{Id: "req-1", CreatedBy: sql.NullString{String: "user-2", Valid: true}}, nil
}

type readScopeParticipants struct {
	model.RequirementParticipantsModel
}

type readScopeBugs struct{ model.BugsModel }

func (readScopeBugs) FindList(context.Context, model.BugsFilter, int, int) ([]*model.Bugs, int64, error) {
	return nil, 0, errors.New("list reached")
}

func TestReadScopeHandlersForbidForeignObjects(t *testing.T) {
	const requirementID = "6d22a6e1-2ff4-4fc6-b1ad-8c0584bcaa3f"

	spaceReq := readScopeRequest(http.MethodGet, "/api/spaces/space-other", map[string]string{"id": "space-other"})
	spaceRec := httptest.NewRecorder()
	GetSpaceHandler(&svc.ServiceContext{SpaceRepo: readScopeSpaceRepo{}}).ServeHTTP(spaceRec, spaceReq)
	if spaceRec.Code != http.StatusForbidden {
		t.Fatalf("GetSpace status = %d", spaceRec.Code)
	}

	missingReq := readScopeRequest(http.MethodGet, "/api/spaces/missing", map[string]string{"id": "missing"})
	missingRec := httptest.NewRecorder()
	GetSpaceHandler(&svc.ServiceContext{SpaceRepo: readScopeSpaceRepo{err: repo.ErrSpaceNotFound}}).ServeHTTP(missingRec, missingReq)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing space status = %d", missingRec.Code)
	}

	projectSvc := &svc.ServiceContext{ProjectRepo: readScopeProjectRepo{}}
	projectRec := httptest.NewRecorder()
	GetProjectHandler(projectSvc).ServeHTTP(projectRec, readScopeRequest(http.MethodGet, "/api/projects/project-1", map[string]string{"id": "project-1"}))
	if projectRec.Code != http.StatusForbidden {
		t.Fatalf("GetProject status = %d", projectRec.Code)
	}
	membersRec := httptest.NewRecorder()
	ListProjectMembersHandler(projectSvc).ServeHTTP(membersRec, readScopeRequest(http.MethodGet, "/api/projects/project-1/members", map[string]string{"id": "project-1"}))
	if membersRec.Code != http.StatusForbidden {
		t.Fatalf("ListProjectMembers status = %d", membersRec.Code)
	}
	scheduleRec := httptest.NewRecorder()
	ListProjectScheduleHandler(&svc.ServiceContext{
		ProjectRepo: readScopeProjectRepo{},
		ModelStores: svc.ModelStores{
			RequirementsModel:     readScopeRequirements{},
			RequirementNodesModel: stubRequirementNodes{},
			WorkItemsModel:        stubWorkItems{},
		},
	}).ServeHTTP(scheduleRec, readScopeRequest(http.MethodGet, "/api/projects/project-1/schedule", map[string]string{"projectId": "project-1"}))
	if scheduleRec.Code != http.StatusForbidden {
		t.Fatalf("ListProjectSchedule status = %d", scheduleRec.Code)
	}

	requirementSvc := &svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel:            readScopeRequirements{},
		RequirementParticipantsModel: readScopeParticipants{},
	}}
	requirementRec := httptest.NewRecorder()
	GetLifecycleRequirementHandler(requirementSvc).ServeHTTP(requirementRec, readScopeRequest(http.MethodGet, "/api/requirements/"+requirementID, map[string]string{"id": requirementID}))
	if requirementRec.Code != http.StatusForbidden {
		t.Fatalf("GetRequirement status = %d", requirementRec.Code)
	}
	requirementMembersRec := httptest.NewRecorder()
	ListRequirementMembersHandler(requirementSvc).ServeHTTP(requirementMembersRec, readScopeRequest(http.MethodGet, "/api/requirements/"+requirementID+"/members", map[string]string{"id": requirementID}))
	if requirementMembersRec.Code != http.StatusForbidden {
		t.Fatalf("ListRequirementMembers status = %d", requirementMembersRec.Code)
	}
	cardRec := httptest.NewRecorder()
	GetLifecycleRequirementCardHandler(requirementSvc).ServeHTTP(cardRec, readScopeRequest(http.MethodGet, "/api/requirements/"+requirementID+"/cards/card-1", map[string]string{"id": requirementID, "cardId": "card-1"}))
	if cardRec.Code != http.StatusForbidden {
		t.Fatalf("GetRequirementCard status = %d", cardRec.Code)
	}

	bugRec := httptest.NewRecorder()
	ListBugsHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: readScopeBugs{}}}).ServeHTTP(bugRec, readScopeRequest(http.MethodGet, "/api/bugs?spaceId=space-other", nil))
	if bugRec.Code != http.StatusForbidden {
		t.Fatalf("ListBugs foreign status = %d", bugRec.Code)
	}
	emptyBugRec := httptest.NewRecorder()
	ListBugsHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{BugsModel: readScopeBugs{}}}).ServeHTTP(emptyBugRec, readScopeRequest(http.MethodGet, "/api/bugs", nil))
	if emptyBugRec.Code == http.StatusForbidden {
		t.Fatalf("ListBugs empty spaceId status = %d", emptyBugRec.Code)
	}
}

type stubRequirementNodes struct{ model.RequirementNodesModel }

type stubWorkItems struct{ model.WorkItemsModel }
