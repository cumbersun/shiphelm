package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

type roleScopeBusinessScopeRepo struct {
	repo.BusinessScopeRepo
	managedSpaceIDs []string
}

func (r roleScopeBusinessScopeRepo) GetManagedSpaceIDs(context.Context, string) ([]string, error) {
	return r.managedSpaceIDs, nil
}

type roleScopeUsersModel struct {
	model.UsersModel
	count int64
}

func (m roleScopeUsersModel) CountDirectoryUsers(context.Context, model.DirectoryUsersParams) (int64, error) {
	return m.count, nil
}

func (m roleScopeUsersModel) FindDirectoryUsers(context.Context, model.DirectoryUsersParams) ([]*model.UserDirectoryRow, error) {
	return []*model.UserDirectoryRow{}, nil
}

func newSpaceAdminRoleScopeLogic(managedSpaceIDs []string, userCount int64) *UserRoleScopeLogic {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":  true,
		"is_system_admin": false,
	})
	return NewUserRoleScopeLogic(ctx, &svc.ServiceContext{
		DefaultDB:         &gorm.DB{},
		BusinessScopeRepo: roleScopeBusinessScopeRepo{managedSpaceIDs: managedSpaceIDs},
		ModelStores:       svc.ModelStores{UsersModel: roleScopeUsersModel{count: userCount}},
	})
}

func TestSpaceAdminRoleScopeRequiresManagedSpace(t *testing.T) {
	logic := newSpaceAdminRoleScopeLogic([]string{"space-1"}, 1)
	owner := true
	_, err := logic.BatchPut(&types.BatchPutUserRoleScopesRequest{Items: []types.BatchPutUserRoleScopeItem{{
		UserID: "11111111-1111-1111-1111-111111111111", Owner: &owner,
	}}})
	if !errors.Is(err, ErrRoleManagementSpaceRequired) {
		t.Fatalf("BatchPut() error = %v, want ErrRoleManagementSpaceRequired", err)
	}

	_, err = logic.BatchPut(&types.BatchPutUserRoleScopesRequest{SpaceID: "space-2", Items: []types.BatchPutUserRoleScopeItem{{
		UserID: "11111111-1111-1111-1111-111111111111", Owner: &owner,
	}}})
	if !errors.Is(err, ErrRoleManagementSpaceDenied) {
		t.Fatalf("BatchPut() error = %v, want ErrRoleManagementSpaceDenied", err)
	}
}

func TestSpaceAdminRoleScopeRejectsNonOwnerChanges(t *testing.T) {
	logic := newSpaceAdminRoleScopeLogic([]string{"space-1"}, 1)
	owner := true
	_, err := logic.BatchPut(&types.BatchPutUserRoleScopesRequest{SpaceID: "space-1", Items: []types.BatchPutUserRoleScopeItem{{
		UserID: "11111111-1111-1111-1111-111111111111", SystemAdmin: true, Owner: &owner,
	}}})
	if !errors.Is(err, ErrRoleManagementOwnerOnly) {
		t.Fatalf("BatchPut() error = %v, want ErrRoleManagementOwnerOnly", err)
	}
}

func TestSpaceAdminRoleScopeRejectsUserOutsideSpace(t *testing.T) {
	logic := newSpaceAdminRoleScopeLogic([]string{"space-1"}, 0)
	owner := true
	_, err := logic.BatchPut(&types.BatchPutUserRoleScopesRequest{SpaceID: "space-1", Items: []types.BatchPutUserRoleScopeItem{{
		UserID: "11111111-1111-1111-1111-111111111111", Owner: &owner,
	}}})
	if !errors.Is(err, ErrRoleManagementUserDenied) {
		t.Fatalf("BatchPut() error = %v, want ErrRoleManagementUserDenied", err)
	}
}
