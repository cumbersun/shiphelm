package logic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type agentGroupedPagingRepo struct{ agentBoardPagingRepo }

func (r *agentGroupedPagingRepo) FindBoardColumnItems(_ context.Context, _ string, _ time.Time, status string, cursor *repo.WorkbenchBoardCursor, limit int, _ ...types.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, int, error) {
	var page []repo.WorkbenchBoardRow
	total := 0
	for _, row := range r.rows {
		if row.Status != status {
			continue
		}
		total++
		if cursor != nil && row.ID <= cursor.ID {
			continue
		}
		if len(page) < limit {
			page = append(page, row)
		}
	}
	return page, total, nil
}

func (r *agentGroupedPagingRepo) FindBoardRequirementItems(_ context.Context, _ string, _ time.Time, status string, requirements []string, _ ...types.WorkbenchBoardFilter) ([]repo.WorkbenchBoardRow, error) {
	var rows []repo.WorkbenchBoardRow
	for _, row := range r.rows {
		for _, id := range requirements {
			if row.Status == status && row.RequirementID != nil && *row.RequirementID == id {
				rows = append(rows, row)
				break
			}
		}
	}
	return rows, nil
}

func TestV2WorkbenchFlatPagesDoNotHydrateOrRepeatRequirementSiblings(t *testing.T) {
	for _, size := range []int{1, 2, 3} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			store := &agentGroupedPagingRepo{}
			requirement := "shared-requirement"
			for i := range 5 {
				store.rows = append(store.rows, repo.WorkbenchBoardRow{
					ID: fmt.Sprintf("wi-%03d", i), Status: "in_progress", WorkItemType: "requirement",
					RequirementID: &requirement, RequirementCount: 5, UpdatedAt: time.Unix(1720000000, 0).UTC(),
				})
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "self")
			service := &svc.ServiceContext{}
			service.WorkbenchBoardRepo = store
			logic := NewAgentMCPLogic(ctx, service)
			request := types.AgentWorkbenchBoardRequest{Status: "in_progress", ResourceTypes: []string{"work_item"}, PageSize: size}
			seen := map[string]bool{}
			for page := 0; ; page++ {
				if page > 5 {
					t.Fatal("cursor did not terminate")
				}
				result, err := logic.QueryWorkbenchBoard(&request)
				if err != nil {
					t.Fatal(err)
				}
				column := result.Columns[0]
				if column.Count != 5 || column.ResourceCounts["work_item"] != 5 || len(column.Rows) > size {
					t.Fatalf("page must be bounded with stable entity counts: count=%d resources=%v rows=%d size=%d", column.Count, column.ResourceCounts, len(column.Rows), size)
				}
				for _, row := range column.Rows {
					if seen[row.EntityID] {
						t.Fatalf("repeated work item %s", row.EntityID)
					}
					seen[row.EntityID] = true
				}
				request.Cursor = column.NextCursor
				if request.Cursor == "" {
					break
				}
			}
			if len(seen) != 5 {
				t.Fatalf("unique detail count=%d, want 5", len(seen))
			}
		})
	}
}
