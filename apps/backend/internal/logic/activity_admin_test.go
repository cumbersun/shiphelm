package logic

import (
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestNormalizeAdminAuditPage(t *testing.T) {
	page, pageSize := normalizeAdminAuditPage(nil)
	if page != 1 || pageSize != types.ActivityDefaultPageSize {
		t.Fatalf("defaults = %d %d", page, pageSize)
	}
	page, pageSize = normalizeAdminAuditPage(&types.AdminAuditLogsQuery{Page: 3, PageSize: 500})
	if page != 3 || pageSize != 100 {
		t.Fatalf("capped page = %d %d", page, pageSize)
	}
}

func TestInternalActivityActorDefaultsToSystem(t *testing.T) {
	actor := internalActivityActor("", "", "codrive_system")
	if actor.Type != activityActorSystem || actor.SystemKey != "codrive_system" {
		t.Fatalf("actor = %#v", actor)
	}
	actor = internalActivityActor("user", "u-1", "")
	if actor.Type != activityActorUser || actor.UserID != "u-1" {
		t.Fatalf("user actor = %#v", actor)
	}
}

func TestFmtActivityInvalidJoinsSentinel(t *testing.T) {
	err := fmtActivityInvalid("audit id is required")
	if !errors.Is(err, ErrActivityInvalidRequest) {
		t.Fatalf("error = %v", err)
	}
}
