package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

type scheduleSpaceMembers struct {
	model.UserGroupMembersModel
	shares bool
	err    error
	calls  int
	userID string
	spaces []string
}

func (m *scheduleSpaceMembers) UserSharesAnySpace(_ context.Context, userID string, spaceIDs []string) (bool, error) {
	m.calls++
	m.userID = userID
	m.spaces = append([]string(nil), spaceIDs...)
	return m.shares, m.err
}

func scheduleScopeCtx(caller string, spaceIDs []string) context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, caller)
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_space_ids": spaceIDs,
	})
}

func TestGetUserScheduleBusyDatesRejectsUserOutsideSharedSpaces(t *testing.T) {
	members := &scheduleSpaceMembers{}
	l := NewLifecycleAPILogic(scheduleScopeCtx("user-1", []string{"space-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: members},
	})

	_, err := l.GetUserScheduleBusyDates("user-other", "2026-10-01", "2026-10-07")
	if !errors.Is(err, ErrUserScheduleSpaceDenied) {
		t.Fatalf("foreign user: got %v", err)
	}
	if members.calls != 1 || members.userID != "user-other" || len(members.spaces) != 1 || members.spaces[0] != "space-1" {
		t.Fatalf("membership lookup user=%q spaces=%v calls=%d", members.userID, members.spaces, members.calls)
	}
	classification := ClassifyAgentMCPError(err)
	if classification.Status != 403 || classification.Code != "PERMISSION_DENIED" {
		t.Fatalf("classification=%+v", classification)
	}

	_, err = l.GetUserScheduleBusyDates("user-missing", "2026-10-01", "2026-10-07")
	if !errors.Is(err, ErrUserScheduleSpaceDenied) {
		t.Fatalf("missing user: got %v", err)
	}
}

func TestGetUserScheduleBusyDatesAllowsSharedSpaceSelfAndUnscoped(t *testing.T) {
	members := &scheduleSpaceMembers{shares: true}
	scoped := NewLifecycleAPILogic(scheduleScopeCtx("user-1", []string{"space-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: members},
	})
	_, err := scoped.GetUserScheduleBusyDates("user-2", "2026-10-01", "2026-10-07")
	if err == nil || err.Error() != "database not configured" {
		t.Fatalf("shared space: got %v", err)
	}
	if members.calls != 1 {
		t.Fatalf("shared space calls=%d", members.calls)
	}

	selfMembers := &scheduleSpaceMembers{}
	self := NewLifecycleAPILogic(scheduleScopeCtx("user-1", []string{"space-1"}), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: selfMembers},
	})
	_, err = self.GetUserScheduleBusyDates("user-1", "2026-10-01", "2026-10-07")
	if err == nil || err.Error() != "database not configured" {
		t.Fatalf("self: got %v", err)
	}
	if selfMembers.calls != 0 {
		t.Fatalf("self lookup calls=%d", selfMembers.calls)
	}

	adminCtx := context.WithValue(scheduleScopeCtx("user-1", []string{"space-1"}), ctxkey.PermissionDataKey, map[string]interface{}{
		"is_system_admin":      true,
		"authorized_space_ids": []string{"space-1"},
	})
	adminMembers := &scheduleSpaceMembers{}
	admin := NewLifecycleAPILogic(adminCtx, &svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: adminMembers},
	})
	_, err = admin.GetUserScheduleBusyDates("user-other", "2026-10-01", "2026-10-07")
	if err == nil || err.Error() != "database not configured" {
		t.Fatalf("admin: got %v", err)
	}
	if adminMembers.calls != 0 {
		t.Fatalf("admin lookup calls=%d", adminMembers.calls)
	}

	openMembers := &scheduleSpaceMembers{}
	open := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1"), &svc.ServiceContext{
		ModelStores: svc.ModelStores{UserGroupMembersModel: openMembers},
	})
	_, err = open.GetUserScheduleBusyDates("user-other", "2026-10-01", "2026-10-07")
	if err == nil || err.Error() != "database not configured" {
		t.Fatalf("unscoped: got %v", err)
	}
	if openMembers.calls != 0 {
		t.Fatalf("unscoped lookup calls=%d", openMembers.calls)
	}
}
