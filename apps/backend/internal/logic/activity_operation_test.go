package logic

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
)

func TestActivityDedupeKeyFollowsRockContract(t *testing.T) {
	t.Parallel()
	got := activityDedupeKey("op-1", "requirement", "req-1", "requirement_status_changed", "")
	if got != "op-1:requirement:req-1:requirement_status_changed" {
		t.Fatalf("got %q", got)
	}
	got = activityDedupeKey("op-1", "requirement", "req-1", "requirement_bug_linked", "bug-1")
	if got != "op-1:requirement:req-1:requirement_bug_linked:bug-1" {
		t.Fatalf("got %q", got)
	}
	got = activityDedupeKey("op-1", "project", "proj-1", "project_member_added", "usr-123")
	if got != "op-1:project:proj-1:project_member_added:usr-123" {
		t.Fatalf("got %q", got)
	}
}

func TestBindActivityOperationReusesExistingID(t *testing.T) {
	t.Parallel()
	ctx := withActivityOperationID(context.Background(), "client-op")
	ctx = bindActivityOperation(ctx)
	if got := activityOperationIDFromContext(ctx); got != "client-op" {
		t.Fatalf("operation id = %q", got)
	}
}

func TestSameContextSharesOperationIDAcrossBuilders(t *testing.T) {
	t.Parallel()
	ctx := bindActivityOperation(context.Background())
	first := activityOperationID(ctx)
	second := activityOperationID(ctx)
	if first == "" || first != second {
		t.Fatalf("shared operation id first=%q second=%q", first, second)
	}
	if activityDedupeKey(first, "bug", "bug-1", "bug_status_changed", "") == activityDedupeKey(newActivityOperationID(), "bug", "bug-1", "bug_status_changed", "") {
		t.Fatal("different operation ids must not produce the same dedupe key")
	}
}

func TestNormalizeActivityCommandFillsOperationIDFromContext(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), ctxkey.ActivityOperationIDKey, "op-from-ctx")
	command, err := normalizeActivityCommand(ctx, CreateActivityEventCommand{
		ObjectType: "bug", ObjectID: "bug-1", EventType: "bug_status_changed",
		ActionType: "status_flow", Source: "web", DedupeKey: "preset",
	}, time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if command.OperationID != "op-from-ctx" {
		t.Fatalf("operation id = %q", command.OperationID)
	}
}

func TestBuildWorkItemPatchActivityEventsShareOperationIDAndRockKeys(t *testing.T) {
	t.Parallel()
	ctx := withActivityOperationID(context.Background(), "save-1")
	before := &model.WorkItems{
		Id: "wi-1", Status: "pending", Extra: `{"agent_fields":{"priority":"P2"},"due_date":"2026-08-01"}`,
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 8, 10, 0, 0, 0, 0, time.UTC), Valid: true},
	}
	after := &model.WorkItems{
		Id: "wi-1", Status: "in_progress", Extra: `{"agent_fields":{"priority":"P1"},"due_date":"2026-08-12"}`,
		PlannedStartAt: sql.NullTime{Time: time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC), Valid: true},
		PlannedEndAt:   sql.NullTime{Time: time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC), Valid: true},
		UpdatedAt:      time.Date(2026, 8, 13, 1, 0, 0, 0, time.UTC),
	}
	commands := buildWorkItemPatchActivityEvents(ctx, before, after)
	if len(commands) == 0 {
		t.Fatal("expected patch events")
	}
	for _, command := range commands {
		if command.OperationID != "save-1" {
			t.Fatalf("operation id = %q", command.OperationID)
		}
		if !strings.HasPrefix(command.DedupeKey, "save-1:task:wi-1:") {
			t.Fatalf("dedupe key = %q", command.DedupeKey)
		}
		if strings.Count(command.DedupeKey, ":") != 3 {
			t.Fatalf("field changes should be 4 segments, got %q", command.DedupeKey)
		}
	}
}
