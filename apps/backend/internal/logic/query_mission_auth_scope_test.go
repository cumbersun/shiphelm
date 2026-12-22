package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

func TestMissionAuthScopeIncludesCreatorAndParticipants(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{"biz-allowed"},
	})
	l := &SearchQueryLogic{ctx: ctx}

	sql, args, enabled, err := l.buildAuthBusinessScopeFilter("mission")
	if err != nil {
		t.Fatalf("buildAuthBusinessScopeFilter: %v", err)
	}
	if !enabled {
		t.Fatal("expected mission auth filter to be enabled")
	}

	if !strings.Contains(sql, "mission_business") {
		t.Fatalf("missing authorized business EXISTS: %s", sql)
	}
	if !strings.Contains(sql, "m.created_by = ?") {
		t.Fatalf("creator must remain visible without business permission: %s", sql)
	}
	if !strings.Contains(sql, "mission_members") ||
		!strings.Contains(sql, "OWNER") ||
		!strings.Contains(sql, "PARTICIPANT") {
		t.Fatalf("participants/owners must remain visible without business permission: %s", sql)
	}
	if !strings.Contains(sql, " OR ") {
		t.Fatalf("business and mine conditions must be OR, got: %s", sql)
	}
	if strings.Contains(sql, " AND m.created_by") {
		t.Fatalf("created_by must not be AND-ed with business scope: %s", sql)
	}
	if len(args) != 3 {
		t.Fatalf("args len = %d, want 3 (business ids, created_by, member)", len(args))
	}
	if args[1] != "user-1" || args[2] != "user-1" {
		t.Fatalf("user args = %#v, want user-1 twice", args)
	}
}
