package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func readScopeCtx(spaceIDs, businessIDs []string) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids":    spaceIDs,
		"authorized_business_ids": businessIDs,
	})
}

func readScopeAdminCtx() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	})
}

type readScopeUsers struct {
	model.UsersModel
	params model.DirectoryUsersParams
	calls  int
}

func (m *readScopeUsers) CountDirectoryUsers(_ context.Context, params model.DirectoryUsersParams) (int64, error) {
	m.calls++
	m.params = params
	return 0, nil
}

type readScopeAliases struct {
	model.LarkDepartmentAliasesModel
	calls int
}

func (m *readScopeAliases) FindActiveByKeyword(context.Context, string) ([]*model.LarkDepartmentAlias, error) {
	m.calls++
	return nil, nil
}

func TestListUsersKeepsMasterDirectory(t *testing.T) {
	users := &readScopeUsers{}
	aliases := &readScopeAliases{}
	logicSvc := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UsersModel: users, LarkDepartmentAliasesModel: aliases},
	})

	resp, err := logicSvc.ListUsers(&types.LifecycleUsersQuery{Keyword: "研发"})
	if err != nil {
		t.Fatalf("ListUsers() error = %v", err)
	}
	if users.calls != 1 || len(users.params.SpaceIDs) != 0 {
		t.Fatalf("directory params = %+v calls=%d", users.params, users.calls)
	}
	if aliases.calls != 1 {
		t.Fatalf("department fallback calls = %d, want 1", aliases.calls)
	}
	if resp.Total != 0 {
		t.Fatalf("total = %d, want 0", resp.Total)
	}

	empty := &readScopeUsers{}
	emptyLogic := NewLifecycleAPILogic(readScopeCtx(nil, nil), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UsersModel: empty},
	})
	resp, err = emptyLogic.ListUsers(&types.LifecycleUsersQuery{})
	if err != nil {
		t.Fatalf("empty scope ListUsers() error = %v", err)
	}
	if empty.calls != 1 || len(empty.params.SpaceIDs) != 0 || resp.Total != 0 {
		t.Fatalf("empty scope calls=%d total=%d params=%+v", empty.calls, resp.Total, empty.params)
	}

	if _, err := emptyLogic.ListScheduledUsers(&types.ScheduledUsersQuery{}); err == nil || err.Error() != "database not configured" {
		t.Fatalf("scheduled users error = %v, want database not configured", err)
	}

	adminUsers := &readScopeUsers{}
	admin := NewLifecycleAPILogic(readScopeAdminCtx(), &svc.ServiceContext{ModelStores: svc.ModelStores{UsersModel: adminUsers}})
	if _, err := admin.ListUsers(&types.LifecycleUsersQuery{}); err != nil {
		t.Fatalf("admin ListUsers() error = %v", err)
	}
	if adminUsers.calls != 1 || len(adminUsers.params.SpaceIDs) != 0 {
		t.Fatalf("admin params = %+v", adminUsers.params)
	}

	unscopedUsers := &readScopeUsers{}
	unscopedAliases := &readScopeAliases{}
	unscoped := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UsersModel: unscopedUsers, LarkDepartmentAliasesModel: unscopedAliases},
	})
	if _, err := unscoped.ListUsers(&types.LifecycleUsersQuery{Keyword: "研发"}); err != nil {
		t.Fatalf("unscoped ListUsers() error = %v", err)
	}
	if len(unscopedUsers.params.SpaceIDs) != 0 || unscopedAliases.calls != 1 {
		t.Fatalf("unscoped params=%+v fallback=%d", unscopedUsers.params, unscopedAliases.calls)
	}
}

type readScopeSpaceRepo struct {
	repo.SpaceRepository
	row repo.SpaceRecord
	err error
}

func (r readScopeSpaceRepo) Get(context.Context, string) (repo.SpaceRecord, error) {
	return r.row, r.err
}

func TestGetSpaceRequiresAuthorizedSpace(t *testing.T) {
	logicSvc := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{
		SpaceRepo: readScopeSpaceRepo{row: repo.SpaceRecord{ID: "space-other"}},
	})
	if _, err := logicSvc.GetSpace("space-other"); !errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("foreign space: got %v", err)
	}

	missing := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{
		SpaceRepo: readScopeSpaceRepo{err: repo.ErrSpaceNotFound},
	})
	if _, err := missing.GetSpace("missing"); err == nil || err.Error() != "space not found" {
		t.Fatalf("missing space: got %v", err)
	}

	admin := NewLifecycleAPILogic(readScopeAdminCtx(), &svc.ServiceContext{
		SpaceRepo: readScopeSpaceRepo{err: repo.ErrSpaceNotFound},
	})
	if _, err := admin.GetSpace("space-other"); err == nil || errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("admin missing space: got %v", err)
	}
}

type readScopeProjectRepo struct {
	repo.ProjectRepository
	row   repo.ProjectRecord
	err   error
	calls int
}

func (r *readScopeProjectRepo) Get(context.Context, string) (repo.ProjectRecord, error) {
	r.calls++
	return r.row, r.err
}

type readScopeRequirements struct {
	model.RequirementsModel
	row    *model.Requirements
	err    error
	filter model.RequirementsFilter
	calls  int
}

func (m *readScopeRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	m.calls++
	return m.row, m.err
}

func (m *readScopeRequirements) Count(_ context.Context, filter model.RequirementsFilter) (int64, error) {
	m.calls++
	m.filter = filter
	return 0, nil
}

func TestProjectReadsRequireAuthorizedSpace(t *testing.T) {
	project := &readScopeProjectRepo{row: repo.ProjectRecord{ID: "project-1", SpaceID: "space-other"}}
	requirements := &readScopeRequirements{}
	logicSvc := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, []string{"biz-1"}), &svc.ServiceContext{
		ProjectRepo: project,
		ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: readScopeNodes{}, WorkItemsModel: readScopeWorkItems{}},
	})

	if _, err := logicSvc.GetProject("project-1"); !errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("GetProject foreign: got %v", err)
	}
	if _, err := logicSvc.ListProjectMembers("project-1", 1, 20, ""); !errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("ListProjectMembers foreign: got %v", err)
	}
	if _, err := logicSvc.GetProjectSchedule("project-1"); !errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("GetProjectSchedule foreign: got %v", err)
	}
	if requirements.calls != 0 {
		t.Fatalf("schedule counted requirements before the space check: %d", requirements.calls)
	}

	missing := &readScopeProjectRepo{err: repo.ErrProjectNotFound}
	missingLogic := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{ProjectRepo: missing})
	if _, err := missingLogic.GetProject("missing"); err == nil || err.Error() != "project not found" {
		t.Fatalf("missing project: got %v", err)
	}

	allowed := &readScopeProjectRepo{row: repo.ProjectRecord{ID: "project-1", SpaceID: "space-1"}}
	allowedLogic := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{
		ProjectRepo: allowed,
		ModelStores: svc.ModelStores{RequirementsModel: requirements, RequirementNodesModel: readScopeNodes{}, WorkItemsModel: readScopeWorkItems{}},
	})
	resp, err := allowedLogic.GetProjectSchedule("project-1")
	if err != nil {
		t.Fatalf("authorized schedule: %v", err)
	}
	if len(resp.Requirements) != 0 {
		t.Fatalf("authorized schedule requirements = %d", len(resp.Requirements))
	}
}

type readScopeNodes struct{ model.RequirementNodesModel }

type readScopeWorkItems struct{ model.WorkItemsModel }

type readScopeParticipants struct {
	model.RequirementParticipantsModel
}

func TestRequirementReadsUseExistingVisibility(t *testing.T) {
	row := &model.Requirements{Id: "req-1", CreatedBy: sql.NullString{String: "user-2", Valid: true}}
	requirements := &readScopeRequirements{row: row}
	logicSvc := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, []string{"biz-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			RequirementsModel:            requirements,
			RequirementParticipantsModel: readScopeParticipants{},
		},
	})

	if _, err := logicSvc.GetRequirement("req-1"); !errors.Is(err, ErrAgentRequirementPermissionDenied) {
		t.Fatalf("GetRequirement: got %v", err)
	}
	if _, err := logicSvc.ListRequirementMembers("req-1", 1, 20, ""); !errors.Is(err, ErrAgentRequirementPermissionDenied) {
		t.Fatalf("ListRequirementMembers: got %v", err)
	}
	if _, err := logicSvc.GetRequirementCard("req-1", "card-1"); !errors.Is(err, ErrAgentRequirementPermissionDenied) {
		t.Fatalf("GetRequirementCard: got %v", err)
	}

	missing := &readScopeRequirements{err: model.ErrNotFound}
	missingLogic := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, nil), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: missing},
	})
	if _, err := missingLogic.GetRequirement("missing"); err == nil || err.Error() != "requirement not found" {
		t.Fatalf("missing requirement: got %v", err)
	}

	creatorRow := &model.Requirements{Id: "req-1", Title: "可见需求", CreatedBy: sql.NullString{String: "user-1", Valid: true}}
	creator := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, []string{"biz-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: &readScopeRequirements{row: creatorRow}},
	})
	if err := creator.ensureScopedRequirementReadable("req-1"); err != nil {
		t.Fatalf("creator readable: %v", err)
	}

	unscoped := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: &readScopeRequirements{row: row}},
	})
	if err := unscoped.ensureScopedRequirementReadable("req-1"); err != nil {
		t.Fatalf("unscoped readable: %v", err)
	}
}

func TestListRequirementsScopeAllKeepsInjectedScope(t *testing.T) {
	requirements := &readScopeRequirements{}
	logicSvc := NewLifecycleAPILogic(readScopeCtx([]string{"space-1"}, []string{"biz-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: requirements},
	})
	if _, err := logicSvc.ListRequirements(&types.LifecycleRequirementsQuery{Scope: "all"}); err != nil {
		t.Fatalf("scoped scope=all: %v", err)
	}
	if len(requirements.filter.BusinessIDs) != 1 || requirements.filter.BusinessIDs[0] != "biz-1" || requirements.filter.CurrentUserID != "user-1" {
		t.Fatalf("scoped filter = %+v", requirements.filter)
	}

	unscopedRequirements := &readScopeRequirements{}
	unscoped := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		ModelStores: svc.ModelStores{RequirementsModel: unscopedRequirements},
	})
	if _, err := unscoped.ListRequirements(&types.LifecycleRequirementsQuery{Scope: "all"}); err != nil {
		t.Fatalf("unscoped scope=all: %v", err)
	}
	if unscopedRequirements.filter.BusinessIDs != nil || unscopedRequirements.filter.CurrentUserID != "" {
		t.Fatalf("unscoped filter = %+v", unscopedRequirements.filter)
	}
}

type readScopeBugs struct {
	model.BugsModel
	calls int
}

func (m *readScopeBugs) FindList(context.Context, model.BugsFilter, int, int) ([]*model.Bugs, int64, error) {
	m.calls++
	return nil, 0, errors.New("list reached")
}

type readScopeBusinesses struct {
	repo.BusinessScopeRepo
	calls int
}

func (r *readScopeBusinesses) GetBusinessIDsBySpaceIDs(context.Context, []string) ([]string, error) {
	r.calls++
	return []string{"biz-1"}, nil
}

func TestListBugsRejectsForeignSpace(t *testing.T) {
	bugs := &readScopeBugs{}
	businesses := &readScopeBusinesses{}
	logicSvc := NewBugLogic(readScopeCtx([]string{"space-1"}, []string{"biz-1"}), &svc.ServiceContext{
		BusinessScopeRepo: businesses,
		ModelStores:       svc.ModelStores{BugsModel: bugs},
	})
	if _, err := logicSvc.List(&types.BugsQuery{SpaceId: "space-other"}); !errors.Is(err, ErrPermSpaceRead) {
		t.Fatalf("foreign space: got %v", err)
	}
	if bugs.calls != 0 || businesses.calls != 0 {
		t.Fatalf("foreign space queried bugs=%d businesses=%d", bugs.calls, businesses.calls)
	}

	if _, err := logicSvc.List(&types.BugsQuery{}); !errors.Is(err, ErrPermSpaceRead) {
		if bugs.calls != 1 {
			t.Fatalf("empty spaceId calls=%d err=%v", bugs.calls, err)
		}
	} else {
		t.Fatal("empty spaceId was denied")
	}

	adminBugs := &readScopeBugs{}
	adminBusinesses := &readScopeBusinesses{}
	admin := NewBugLogic(readScopeAdminCtx(), &svc.ServiceContext{
		BusinessScopeRepo: adminBusinesses,
		ModelStores:       svc.ModelStores{BugsModel: adminBugs},
	})
	if _, err := admin.List(&types.BugsQuery{SpaceId: "space-other"}); errors.Is(err, ErrPermSpaceRead) || adminBugs.calls != 1 {
		t.Fatalf("admin foreign space calls=%d err=%v", adminBugs.calls, err)
	}

	classification := ClassifyAgentMCPError(ErrPermSpaceRead)
	if classification.Status != 403 || classification.Code != "PERMISSION_DENIED" {
		t.Fatalf("classification = %+v", classification)
	}
}
