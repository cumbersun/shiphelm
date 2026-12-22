package workbench

import (
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
)

func TestAcceptanceMissionBoardProjection(t *testing.T) {
	for _, status := range []string{"pending", "in_progress", "completed"} {
		t.Run(status, func(t *testing.T) {
			var row model.BoardMissionRow
			// JSON builds the model fixture without requiring the new field to exist;
			// an absent task-type mapping must fail business assertions, not compilation.
			if err := json.Unmarshal([]byte(`{"ID":"review","TaskType":"acceptance","Status":"`+status+`","HasMaterials":true}`), &row); err != nil {
				t.Fatal(err)
			}
			got, ok := boardMissionStatus(row)
			want := BoardPendingReview
			if status == "completed" {
				want = BoardCompleted
			}
			if !ok || got != want {
				t.Errorf("acceptance did not use ordinary material lane: %s %v", got, ok)
			}
			start := time.Date(2026, 11, 5, 16, 0, 0, 0, time.UTC)
			end := time.Date(2026, 11, 13, 16, 0, 0, 0, time.UTC)
			row.PlannedStartAt, row.PlannedEndAt = &start, &end
			dto := boardMissionDTO(row, got)
			raw, _ := json.Marshal(dto)
			var fields map[string]any
			_ = json.Unmarshal(raw, &fields)
			if fields["taskType"] != "acceptance" || fields["canEdit"] != true {
				t.Error("acceptance board lost ordinary edit capability", fields)
			}
			if dto.ScheduleStart != "2026-11-06" || dto.ScheduleEnd != "2026-11-13" {
				t.Error("acceptance Shanghai schedule shifted", dto.ScheduleStart, dto.ScheduleEnd)
			}
		})
	}
	normal := model.BoardMissionRow{Status: "pending", HasMaterials: true}
	if got, ok := boardMissionStatus(normal); !ok || got != BoardPendingReview {
		t.Fatal("ordinary mission material behavior changed", got, ok)
	}
}
