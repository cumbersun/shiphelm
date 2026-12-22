package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type patchScheduleWorkItemStore struct {
	model.WorkItemsModel
	row *model.WorkItems
}

func (s *patchScheduleWorkItemStore) FindOne(context.Context, string) (*model.WorkItems, error) {
	copied := *s.row
	return &copied, nil
}

func (s *patchScheduleWorkItemStore) UpdateRuntimeFields(_ context.Context, wi *model.WorkItems) error {
	*s.row = *wi
	return nil
}

func TestValidateWorkItemMutationPermission(t *testing.T) {
	row := &model.WorkItems{AssigneeUserId: sql.NullString{String: "owner", Valid: true}}
	if err := validateWorkItemMutationPermission(false, "owner", row); err != nil {
		t.Fatalf("owner should be allowed: %v", err)
	}
	if err := validateWorkItemMutationPermission(true, "admin", row); err != nil {
		t.Fatalf("admin should be allowed: %v", err)
	}
	if err := validateWorkItemMutationPermission(false, "other", row); !errors.Is(err, ErrWorkItemMutationForbidden) {
		t.Fatalf("other user error=%v", err)
	}
}

func TestPatchWorkItemAllowsPlannedEndBeforeStart(t *testing.T) {
	start := time.Date(2026, 10, 20, 0, 0, 0, 0, time.UTC)
	row := &model.WorkItems{
		Id:             "work-schedule-1",
		WorkItemType:   "bug",
		Title:          "schedule",
		Status:         "pending",
		PlannedStartAt: sql.NullTime{Time: start, Valid: true},
		UpdatedAt:      start,
	}
	store := &patchScheduleWorkItemStore{row: row}
	service := NewWorkItemService(context.Background(), &svc.ServiceContext{
		ModelStores: svc.ModelStores{WorkItemsModel: store},
	})
	end := "2026-10-12"
	updated, err := service.patchRow(row.Id, &types.PatchWorkItemRequest{
		PlannedEndAt: types.NullableString{Set: true, Value: end},
	})
	if err != nil {
		t.Fatalf("patch with end before start should succeed: %v", err)
	}
	if !updated.PlannedEndAt.Valid || updated.PlannedEndAt.Time.Format("2006-01-02") != "2026-10-12" {
		t.Fatalf("planned_end_at=%v", updated.PlannedEndAt)
	}
	if !updated.PlannedStartAt.Valid || !updated.PlannedStartAt.Time.Equal(start) {
		t.Fatalf("planned_start_at should stay %v, got %v", start, updated.PlannedStartAt)
	}
}

func TestValidateWorkItemTitleRejectsOver255Runes(t *testing.T) {
	// 对齐 work_items.title VARCHAR(255)：按字符计，中文与 ASCII 同等。
	if err := validateWorkItemTitle(strings.Repeat("a", 255)); err != nil {
		t.Fatalf("255 ASCII chars should be allowed: %v", err)
	}
	if err := validateWorkItemTitle(strings.Repeat("任", 255)); err != nil {
		t.Fatalf("255 Chinese chars should be allowed: %v", err)
	}
	title256 := "QC-AUTO-" + strings.Repeat("任", 247) + "务"
	if got := utf8.RuneCountInString(title256); got != 256 {
		t.Fatalf("fixture length=%d, want 256", got)
	}
	if err := validateWorkItemTitle(title256); !errors.Is(err, ErrWorkItemTitleTooLong) {
		t.Fatalf("256-char title error=%v", err)
	}
	if err := validateWorkItemTitle(strings.Repeat("a", 256)); !errors.Is(err, ErrWorkItemTitleTooLong) {
		t.Fatalf("256 ASCII chars error=%v", err)
	}
}

func TestValidateExpectedWorkItemVersion(t *testing.T) {
	version := time.Date(2026, 8, 24, 8, 0, 0, 123000000, time.UTC)
	if err := validateExpectedWorkItemVersion(version, version.Format(time.RFC3339Nano)); err != nil {
		t.Fatalf("matching version error=%v", err)
	}
	if err := validateExpectedWorkItemVersion(version, version.Add(-time.Second).Format(time.RFC3339Nano)); !errors.Is(err, ErrWorkItemMutationConflict) {
		t.Fatalf("stale version error=%v", err)
	}
	if err := validateExpectedWorkItemVersion(version, "invalid"); !errors.Is(err, ErrWorkItemMutationInvalidVersion) {
		t.Fatalf("invalid version error=%v", err)
	}
}
