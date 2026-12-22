package workbench

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

func TestCurrentStageScopeReachesAllReadPathsAndCursor(t *testing.T) {
	repository := &filterBoardRepository{}
	service := NewBoardService(repository).WithCurrentStageOnly(true)
	if _, err := service.Query(context.Background(), "u"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.QueryPaginated(context.Background(), "u", 10); err != nil {
		t.Fatal(err)
	}
	if _, err := service.QueryColumnPage(context.Background(), "u", BoardPending, "", 10); err != nil {
		t.Fatal(err)
	}
	for _, filter := range repository.filters {
		if !filter.CurrentStageOnly {
			t.Fatal("scope lost in read path")
		}
	}
	filter, _ := service.boardFilter(time.Now(), nil)
	cursor := encodeBoardCursor(BoardPending, repo.WorkbenchBoardRow{ID: "a", Title: "a", CreatedAt: time.Now()}, time.Now(), filter)
	if _, err := NewBoardService(repository).QueryColumnPage(context.Background(), "u", BoardPending, cursor, 10); err != ErrInvalidBoardCursor {
		t.Fatalf("cross-scope cursor accepted: %v", err)
	}
	if _, err := service.QueryColumnPage(context.Background(), "u", BoardPending, cursor, 10); err != nil {
		t.Fatal(err)
	}
	plain := &BoardResponse{Columns: emptyBoardColumns()}
	scoped := &BoardResponse{Columns: emptyBoardColumns(), snapshotCurrentStageOnly: true}
	if boardRecommendationVersion(plain) == boardRecommendationVersion(scoped) {
		t.Fatal("recommendation snapshots share scopes")
	}
}
