package workbench

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestBoardTaskTypeJSONContract(t *testing.T) {
	for _, tc := range []struct{ kind, subtype string }{
		{"operation", "default"}, {"operation", "review"}, {"operation", "release"},
		{"operation", ""}, {"delivery", ""}, {"", ""},
	} {
		t.Run(tc.kind+"/"+tc.subtype, func(t *testing.T) {
			row := repo.WorkbenchBoardRow{TaskKind: tc.kind, TaskSubType: tc.subtype}
			row.ID, row.Title, row.Status = "task-1", "任务", "pending"
			row.CreatedAt, row.UpdatedAt = time.Now(), time.Now()
			service := NewBoardService(&fakeBoardRepository{rows: []repo.WorkbenchBoardRow{row}})
			first, err := service.QueryPaginated(context.Background(), "user", 30)
			if err != nil {
				t.Fatal(err)
			}
			page, err := service.QueryColumnPage(context.Background(), "user", BoardPending, "", 30)
			if err != nil {
				t.Fatal(err)
			}
			for _, column := range []BoardColumnDTO{first.Columns[0], page.Column} {
				if len(column.Groups) != 1 || len(column.Groups[0].Cards) != 1 {
					t.Fatalf("expected one card: %+v", column)
				}
				encoded, err := json.Marshal(column.Groups[0].Cards[0])
				if err != nil {
					t.Fatal(err)
				}
				var payload map[string]any
				if err := json.Unmarshal(encoded, &payload); err != nil {
					t.Fatal(err)
				}
				for key, want := range map[string]string{"taskKind": tc.kind, "taskSubType": tc.subtype} {
					got, exists := payload[key]
					if (want == "" && exists) || (want != "" && got != want) {
						t.Errorf("%s=%v present=%v want=%q", key, got, exists, want)
					}
				}
			}
		})
	}
}

func TestBoardCardIncludesWorkItemNumber(t *testing.T) {
	number := "TASK-1081"
	row := repo.WorkbenchBoardRow{WorkItemNo: &number}
	payload, err := json.Marshal(boardCard(row, BoardPending))
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ WorkItemNo string }
	if err := json.Unmarshal(payload, &result); err != nil || result.WorkItemNo != "TASK-1081" {
		t.Fatalf("workItemNo = %q, err = %v", result.WorkItemNo, err)
	}
}
