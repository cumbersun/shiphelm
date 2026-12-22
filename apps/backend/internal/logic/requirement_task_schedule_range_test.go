package logic

import (
	"context"
	"database/sql"
	"gateai_aicp/apps/backend/internal/model"
	"testing"
	"time"
)

func TestRequirementTaskScheduleSingleEndKeepsRange(t *testing.T) {
	start := sql.NullTime{Valid: true, Time: time.Date(2026, 10, 13, 0, 0, 0, 0, time.UTC)}
	before := model.WorkItems{Id: "task", RequirementId: "req", Title: "123456", PlannedStartAt: start, PlannedEndAt: sql.NullTime{Valid: true, Time: time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC)}}
	after := before
	after.PlannedEndAt.Time = time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC)
	events := buildRequirementTaskScheduleActivityEvents(context.Background(), &before, &after)
	if len(events) != 1 {
		t.Fatalf("events: %+v", events)
	}
	change := events[0].Detail.Changes[0]
	if change.OldDisplay.Type != ActivityDisplayTypeDateRange || change.OldDisplay.Display != "2026/10/13 - 2026/10/17" || change.NewDisplay.Display != "2026/10/13 - 2026/10/15" {
		t.Fatalf("range snapshots: old=%+v new=%+v", change.OldDisplay, change.NewDisplay)
	}
	after.Title = "renamed"
	if events[0].Detail.DetailTarget["objectName"] != "123456" {
		t.Fatal("historical name changed")
	}
	if len(buildRequirementTaskScheduleActivityEvents(context.Background(), &after, &after)) != 0 {
		t.Fatal("unchanged schedule emitted event")
	}
}
