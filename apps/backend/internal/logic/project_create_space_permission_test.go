package logic

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

type recordingProjectRepo struct {
	repo.ProjectRepository
	creates int
	spaceID string
}

func (r *recordingProjectRepo) Create(_ context.Context, input repo.CreateProjectInput) (repo.ProjectRecord, error) {
	r.creates++
	r.spaceID = input.SpaceID
	return repo.ProjectRecord{}, errors.New("create reached")
}

// projectCreatePmoStub 回答「资源池里是不是 PMO」。calls 用来断言系统管理员不该走到这一步。
type projectCreatePmoStub struct {
	repo.ResourcePoolProfileRepository
	pmo   bool
	err   error
	calls int
}

func (s *projectCreatePmoStub) IsPmo(context.Context, uuid.UUID) (bool, error) {
	s.calls++
	return s.pmo, s.err
}

type projectCreateSystemAdminStub struct {
	model.RoleAssignmentsModel
	admin bool
}

func (s projectCreateSystemAdminStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return s.admin, nil
}

const projectCreateTestUserID = "11111111-1111-4111-8111-111111111111"

func projectCreateTestCtx(permission map[string]interface{}) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, projectCreateTestUserID)
	if permission != nil {
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, permission)
	}
	return ctx
}

// 身份过关（PMO）但不是目标空间的成员：仍然要被空间校验拦下，且是空间那句提示。
func TestCreateProjectRejectsNonMemberSpace(t *testing.T) {
	repoStub := &recordingProjectRepo{}
	ctx := projectCreateTestCtx(map[string]interface{}{"authorized_space_ids": []string{"space-other"}})
	logicSvc := NewLifecycleAPILogic(ctx, &svc.ServiceContext{
		ProjectRepo: repoStub,
		ModelStores: svc.ModelStores{
			UserGroupMembersModel:    spaceMembershipStub{},
			ResourcePoolProfilesRepo: &projectCreatePmoStub{pmo: true},
		},
	})

	_, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name: "越权项目", SpaceID: "space-other", ProjectType: "construction",
	})
	if !errors.Is(err, ErrProjectPermissionDenied) {
		t.Fatalf("create project err=%v, want ErrProjectPermissionDenied", err)
	}
	if err == nil || err.Error() != "您没有权限在此空间创建项目" {
		t.Fatalf("create project message=%v", err)
	}
	if repoStub.creates != 0 {
		t.Fatalf("project repo create calls=%d, want 0", repoStub.creates)
	}
	classification := ClassifyAgentMCPError(err)
	if classification.Status != http.StatusForbidden || classification.Code != "PERMISSION_DENIED" {
		t.Fatalf("classification=%+v", classification)
	}
}

// REQ-9603：只有系统管理员和资源池 PMO 能创建项目。
func TestCreateProjectAllowsSystemAdminAndPmo(t *testing.T) {
	cases := []struct {
		name        string
		ctx         context.Context
		stores      svc.ModelStores
		admins      model.RoleAssignmentsModel
		wantPmoCall bool
	}{
		{
			name:   "system admin from permission context",
			ctx:    projectCreateTestCtx(map[string]interface{}{"is_system_admin": true}),
			stores: svc.ModelStores{},
		},
		{
			// 上下文里没有权限数据（中间件没跑到）时按用户 ID 查库，而不是默认放行或默认拒绝。
			name:   "system admin resolved from database",
			ctx:    projectCreateTestCtx(nil),
			stores: svc.ModelStores{},
			admins: projectCreateSystemAdminStub{admin: true},
		},
		{
			name: "pmo who is a space member",
			ctx:  projectCreateTestCtx(map[string]interface{}{"authorized_space_ids": []string{"space-1"}}),
			stores: svc.ModelStores{
				UserGroupMembersModel: spaceMembershipStub{groupIDs: []string{"group-1"}},
			},
			admins:      projectCreateSystemAdminStub{},
			wantPmoCall: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repoStub := &recordingProjectRepo{}
			pmoStub := &projectCreatePmoStub{pmo: true}
			tc.stores.ResourcePoolProfilesRepo = pmoStub
			logicSvc := NewLifecycleAPILogic(tc.ctx, &svc.ServiceContext{
				ProjectRepo: repoStub, ModelStores: tc.stores, RoleAssignmentsModel: tc.admins,
			})
			_, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
				Name: "本空间项目", SpaceID: "space-1", ProjectType: "construction",
			})
			if errors.Is(err, ErrProjectPermissionDenied) {
				t.Fatalf("allowed caller rejected: %v", err)
			}
			if repoStub.creates != 1 || repoStub.spaceID != "space-1" {
				t.Fatalf("create calls=%d space=%s err=%v", repoStub.creates, repoStub.spaceID, err)
			}
			if (pmoStub.calls > 0) != tc.wantPmoCall {
				t.Fatalf("pmo lookups=%d, wantCall=%v", pmoStub.calls, tc.wantPmoCall)
			}
		})
	}
}

// 这四种身份在 REQ-9603 之前都能建项目，现在都不行；
// 其中「上下文缺权限数据」此前是默认放行，是最容易被悄悄改回去的一条。
func TestCreateProjectRejectsCallersWhoAreNeitherSystemAdminNorPmo(t *testing.T) {
	cases := []struct {
		name   string
		ctx    context.Context
		stores svc.ModelStores
	}{
		{
			name: "space member without pmo role",
			ctx:  projectCreateTestCtx(map[string]interface{}{"authorized_space_ids": []string{"space-1"}}),
			stores: svc.ModelStores{
				UserGroupMembersModel:    spaceMembershipStub{groupIDs: []string{"group-1"}},
				ResourcePoolProfilesRepo: &projectCreatePmoStub{},
			},
		},
		{
			name:   "space admin without pmo role",
			ctx:    projectCreateTestCtx(map[string]interface{}{"managed_space_ids": []string{"space-1"}}),
			stores: svc.ModelStores{ResourcePoolProfilesRepo: &projectCreatePmoStub{}},
		},
		{
			name:   "missing permission context",
			ctx:    projectCreateTestCtx(nil),
			stores: svc.ModelStores{ResourcePoolProfilesRepo: &projectCreatePmoStub{}},
		},
		{
			name:   "no resource pool repository configured",
			ctx:    projectCreateTestCtx(map[string]interface{}{"managed_space_ids": []string{"space-1"}}),
			stores: svc.ModelStores{},
		},
		{
			name:   "anonymous caller",
			ctx:    context.Background(),
			stores: svc.ModelStores{ResourcePoolProfilesRepo: &projectCreatePmoStub{pmo: true}},
		},
		{
			name:   "non uuid user id cannot be a resource pool member",
			ctx:    context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"),
			stores: svc.ModelStores{ResourcePoolProfilesRepo: &projectCreatePmoStub{pmo: true}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repoStub := &recordingProjectRepo{}
			logicSvc := NewLifecycleAPILogic(tc.ctx, &svc.ServiceContext{ProjectRepo: repoStub, ModelStores: tc.stores})
			_, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
				Name: "不该建出来的项目", SpaceID: "space-1", ProjectType: "construction",
			})
			if !errors.Is(err, ErrProjectPermissionDenied) {
				t.Fatalf("err=%v, want ErrProjectPermissionDenied", err)
			}
			if err.Error() != ProjectCreateDeniedMessage {
				t.Fatalf("message=%q, want %q", err.Error(), ProjectCreateDeniedMessage)
			}
			if repoStub.creates != 0 {
				t.Fatalf("project repo create calls=%d, want 0", repoStub.creates)
			}
			classification := ClassifyAgentMCPError(err)
			if classification.Status != http.StatusForbidden || classification.Code != "PERMISSION_DENIED" {
				t.Fatalf("classification=%+v", classification)
			}
		})
	}
}

// 资源池查询出错时既不能当成"是 PMO"放行，也不能伪装成"无权限"——要把错误抛出去。
func TestCreateProjectPropagatesPmoLookupFailure(t *testing.T) {
	repoStub := &recordingProjectRepo{}
	lookupErr := errors.New("resource pool unavailable")
	logicSvc := NewLifecycleAPILogic(projectCreateTestCtx(nil), &svc.ServiceContext{
		ProjectRepo: repoStub,
		ModelStores: svc.ModelStores{ResourcePoolProfilesRepo: &projectCreatePmoStub{err: lookupErr}},
	})
	_, err := logicSvc.CreateProject(&types.CreateLifecycleProjectRequest{
		Name: "项目", SpaceID: "space-1", ProjectType: "construction",
	})
	if !errors.Is(err, lookupErr) || errors.Is(err, ErrProjectPermissionDenied) {
		t.Fatalf("err=%v, want the lookup failure itself", err)
	}
	if repoStub.creates != 0 {
		t.Fatalf("project repo create calls=%d, want 0", repoStub.creates)
	}
}
