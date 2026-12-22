package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type lifecyclePermissionRequirementsModel struct {
	model.RequirementsModel
	spaceID    string
	spaceErr   error
	spaceReads int
}

func (m *lifecyclePermissionRequirementsModel) GetSpaceIDByRequirementID(_ context.Context, _ string) (string, error) {
	m.spaceReads++
	return m.spaceID, m.spaceErr
}

func TestEnsureRequirementLifecyclePermission(t *testing.T) {
	row := &model.Requirements{CreatedBy: sql.NullString{String: "creator-1", Valid: true}}

	creator := &LifecycleAPILogic{ctx: context.WithValue(context.Background(), ctxkey.UserIDKey, "creator-1")}
	if err := creator.ensureRequirementLifecyclePermission(row); err != nil {
		t.Fatalf("creator rejected: %v", err)
	}

	participant := &LifecycleAPILogic{ctx: context.WithValue(context.Background(), ctxkey.UserIDKey, "participant-1")}
	if err := participant.ensureRequirementLifecyclePermission(row); !errors.Is(err, ErrPermRequirementTerminate) {
		t.Fatalf("expected lifecycle permission error, got %v", err)
	}

	adminContext := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	adminContext = context.WithValue(adminContext, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	admin := &LifecycleAPILogic{ctx: adminContext}
	if err := admin.ensureRequirementLifecyclePermission(row); err != nil {
		t.Fatalf("admin rejected: %v", err)
	}
}

func TestEnsureRequirementLifecyclePermissionAllowsManagedSpaceAdmin(t *testing.T) {
	row := &model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "creator-1", Valid: true},
	}
	requirements := &lifecyclePermissionRequirementsModel{spaceID: "space-1"}
	permissionContext := context.WithValue(context.Background(), ctxkey.UserIDKey, "space-admin-1")
	permissionContext = context.WithValue(permissionContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":    true,
		"managed_space_ids": []string{"space-1"},
	})
	lifecycle := &LifecycleAPILogic{
		ctx: permissionContext,
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		}},
	}

	if err := lifecycle.ensureRequirementLifecyclePermission(row); err != nil {
		t.Fatalf("managed space admin rejected: %v", err)
	}
	if requirements.spaceReads != 1 {
		t.Fatalf("space reads = %d, want 1", requirements.spaceReads)
	}
}

func TestEnsureRequirementLifecyclePermissionRejectsOtherSpaceAdmin(t *testing.T) {
	row := &model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "creator-1", Valid: true},
	}
	requirements := &lifecyclePermissionRequirementsModel{spaceID: "space-2"}
	permissionContext := context.WithValue(context.Background(), ctxkey.UserIDKey, "space-admin-1")
	permissionContext = context.WithValue(permissionContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":       true,
		"managed_space_ids":    []string{"space-1"},
		"authorized_space_ids": []string{"space-2"},
	})
	lifecycle := &LifecycleAPILogic{
		ctx: permissionContext,
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		}},
	}

	if err := lifecycle.ensureRequirementLifecyclePermission(row); !errors.Is(err, ErrPermRequirementTerminate) {
		t.Fatalf("expected lifecycle permission error, got %v", err)
	}
}

func TestEnsureRequirementLifecyclePermissionFailsClosedWhenSpaceLookupFails(t *testing.T) {
	row := &model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "creator-1", Valid: true},
	}
	requirements := &lifecyclePermissionRequirementsModel{spaceErr: errors.New("space lookup failed")}
	permissionContext := context.WithValue(context.Background(), ctxkey.UserIDKey, "space-admin-1")
	permissionContext = context.WithValue(permissionContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_space_admin":    true,
		"managed_space_ids": []string{"space-1"},
	})
	lifecycle := &LifecycleAPILogic{
		ctx: permissionContext,
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		}},
	}

	if err := lifecycle.ensureRequirementLifecyclePermission(row); !errors.Is(err, ErrPermRequirementTerminate) {
		t.Fatalf("expected lifecycle permission error, got %v", err)
	}
}

func TestEnsureRequirementLifecyclePermissionDoesNotResolveSpaceForRegularUser(t *testing.T) {
	row := &model.Requirements{
		Id:        "requirement-1",
		CreatedBy: sql.NullString{String: "creator-1", Valid: true},
	}
	requirements := &lifecyclePermissionRequirementsModel{spaceID: "space-1"}
	permissionContext := context.WithValue(context.Background(), ctxkey.UserIDKey, "participant-1")
	permissionContext = context.WithValue(permissionContext, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	lifecycle := &LifecycleAPILogic{
		ctx: permissionContext,
		svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
			RequirementsModel: requirements,
		}},
	}

	if err := lifecycle.ensureRequirementLifecyclePermission(row); !errors.Is(err, ErrPermRequirementTerminate) {
		t.Fatalf("expected lifecycle permission error, got %v", err)
	}
	if requirements.spaceReads != 0 {
		t.Fatalf("space reads = %d, want 0", requirements.spaceReads)
	}
}
