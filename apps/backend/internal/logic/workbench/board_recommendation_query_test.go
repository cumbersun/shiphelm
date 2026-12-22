package workbench

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/taskprogress"
	"testing"
	"time"
)

type recommendedBoardRepo struct {
	fakeBoardRepository
	bugRows    []repo.WorkbenchBoardRow
	candidates []taskprogress.RecommendationCandidate
	inSnapshot bool
	snapshots  int
}

func (r *recommendedBoardRepo) ReadRecommendationSnapshot(ctx context.Context, read func(repo.WorkbenchBoardRepository) error) error {
	r.snapshots++
	r.inSnapshot = true
	defer func() { r.inSnapshot = false }()
	return read(r)
}
func (r *recommendedBoardRepo) FindBoardBugs(context.Context, string, time.Time) ([]repo.WorkbenchBoardRow, error) {
	return r.bugRows, nil
}
func (r *recommendedBoardRepo) FindBoardRecommendation(_ context.Context, user string, _ time.Time) (taskprogress.Recommendation, error) {
	if !r.inSnapshot {
		panic("candidate read escaped snapshot")
	}
	return taskprogress.Recommend(user, nil, r.candidates), nil
}
func (r *recommendedBoardRepo) FindBoardBugProgress(context.Context, []string) (map[string]*taskprogress.BugProgressView, error) {
	return nil, nil
}
func (r *recommendedBoardRepo) FindBoardExecutors(context.Context, []string, []string) (map[string][]taskprogress.ExecutorIdentity, error) {
	return nil, nil
}

func TestBoardRecommendedQueryReadsGlobalCandidatesBeforeFiltering(t *testing.T) {
	at := time.Date(2026, 10, 22, 7, 0, 0, 0, time.UTC)
	bugID, status, severity := "b", "new", "critical"
	r := &recommendedBoardRepo{bugRows: []repo.WorkbenchBoardRow{{ID: "b", BugID: &bugID, BugStatus: &status, BugSeverity: &severity, CreatedAt: at, UpdatedAt: at}}, candidates: []taskprogress.RecommendationCandidate{
		{ObjectType: "task", ObjectID: "hidden-by-filter", Urgency: "RED", Priority: "P0", CreatedAt: at},
		{ObjectType: "bug", ObjectID: "b", Urgency: "RED", Priority: "P1", CreatedAt: at},
	}}
	s := NewBoardService(r).WithRecommendations(true)
	s.now = func() time.Time { return at }
	got, err := s.Query(context.Background(), "self", "bug")
	if err != nil {
		t.Fatal(err)
	}
	card := got.Columns[0].Groups[0].Cards[0]
	if r.snapshots != 1 || got.BoardVersion == "" || got.RecommendationVersion == "" || card.RecommendationRank == nil || *card.RecommendationRank != 2 {
		t.Fatalf("response=%+v card=%+v snapshots=%d", got, card, r.snapshots)
	}
	if _, err := s.QueryColumnPage(context.Background(), "self", BoardPending, "", 1, "bug"); err != nil {
		t.Fatal(err)
	}
	if r.snapshots != 2 {
		t.Fatal("public pagination must use the same full snapshot path")
	}
}
