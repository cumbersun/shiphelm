package logic

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type spaceMembershipStub struct {
	model.UserGroupMembersModel
	groupIDs []string
}

func (s spaceMembershipStub) FindUserGroupIDsBySpace(context.Context, string, string) ([]string, error) {
	return append([]string(nil), s.groupIDs...), nil
}

func TestCapabilitiesStayEmptyForNonMemberSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-other"},
	})
	logicSvc := NewGlobalNavigationLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel: spaceMembershipStub{},
	}})

	resp, err := logicSvc.Capabilities("space-other")
	if err != nil {
		t.Fatal(err)
	}
	if resp.CanCreateRequirement || resp.CanCreateBug {
		t.Fatalf("non-member capabilities = %+v, want false/false", resp)
	}
}

func TestCapabilitiesAllowSpaceMemberToReachPermissionCheck(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin": true,
	})
	allowed, err := callerMayCreateInSpace(ctx, &svc.ServiceContext{}, "space-1")
	if err != nil || !allowed {
		t.Fatalf("system admin allowed=%v err=%v", allowed, err)
	}

	memberCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	memberCtx = context.WithValue(memberCtx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-1"},
	})
	allowed, err = callerMayCreateInSpace(memberCtx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel: spaceMembershipStub{groupIDs: []string{"group-1"}},
	}}, "space-1")
	if err != nil || !allowed {
		t.Fatalf("member allowed=%v err=%v", allowed, err)
	}

	adminCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	adminCtx = context.WithValue(adminCtx, ctxkey.PermissionDataKey, map[string]interface{}{
		"managed_space_ids": []string{"space-1"},
	})
	allowed, err = callerMayCreateInSpace(adminCtx, &svc.ServiceContext{}, "space-1")
	if err != nil || !allowed {
		t.Fatalf("space admin allowed=%v err=%v", allowed, err)
	}

	allowed, err = callerMayCreateInSpace(context.Background(), &svc.ServiceContext{}, "space-1")
	if err != nil || !allowed {
		t.Fatalf("missing permission context allowed=%v err=%v", allowed, err)
	}
}

func TestCreateBugRejectsNonMemberSpace(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": []string{"space-other"},
	})
	logicSvc := NewBugLogic(ctx, &svc.ServiceContext{ModelStores: svc.ModelStores{
		UserGroupMembersModel: spaceMembershipStub{},
	}})
	_, err := logicSvc.Create(&types.CreateBugReq{
		Title: "越权缺陷", Severity: "P2", BugType: "功能", ClientType: types.FlexibleStringSlice{"Web"},
		DiscoveryMethod: "手工", DiscoveryPhase: "测试", SpaceId: "space-other",
	}, false, false)
	if !errors.Is(err, ErrPermSpaceCreate) {
		t.Fatalf("create bug err=%v, want ErrPermSpaceCreate", err)
	}
	classification := ClassifyAgentMCPError(err)
	if classification.Status != http.StatusForbidden || classification.Code != "PERMISSION_DENIED" {
		t.Fatalf("classification=%+v", classification)
	}
}
