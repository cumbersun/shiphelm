package handler

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestStatisticsBoardValidation(t *testing.T) {
	b := statisticsBoard{ID: "demo", Name: "周会", Cards: []statisticsCard{{ID: "one", Kind: "status", W: 6, H: 6}, {ID: "two", Kind: "status", X: 6, W: 6, H: 6}}}
	if !b.valid() {
		t.Fatal("distinct instances of one chart should be supported")
	}
	b.Cards[1].ID = "one"
	if b.valid() {
		t.Fatal("duplicate instance")
	}
	b.Cards[1].ID = "two"
	b.Cards[1].W = 7
	if b.valid() {
		t.Fatal("outside grid")
	}
	b.Cards = nil
	if b.valid() {
		t.Fatal("missing cards")
	}
}

func TestStatisticsBoardRevision(t *testing.T) {
	dsn := os.Getenv("METRICS_TEST_DSN")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	defer pool.Close()
	tx := db.Begin()
	defer tx.Rollback()
	for _, q := range []string{"create temp table projects(id text, meta jsonb, deleted_at timestamp)", "set local search_path=pg_temp", "insert into pg_temp.projects values('p','{\"existing\":1}',null)"} {
		if err = tx.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	cards := []statisticsCard{{ID: "donut", Kind: "priority", W: 6, H: 7}, {ID: "calendar", Kind: "heatmap", X: 6, W: 6, H: 7}}
	for _, s := range []struct {
		id  string
		rev int
		ok  bool
	}{{"demo", 0, true}, {"demo", 0, false}, {"demo", 1, true}, {"another", 0, true}} {
		ok, e := saveStatisticsBoard(ctx, tx, "p", statisticsBoard{ID: s.id, Revision: s.rev, Name: "专题", Cards: cards})
		if e != nil || ok != s.ok {
			t.Fatalf("%+v: %v %v", s, ok, e)
		}
	}
	cfg, e := readStatisticsBoardConfig(ctx, tx, "p", false)
	boards := cfg.Boards
	if e != nil || boards["demo"].Revision != 2 || boards["another"].Revision != 1 {
		t.Fatalf("%+v %v", boards, e)
	}
	if got := boards["demo"].Cards; len(got) != len(cards) || got[0] != cards[0] || got[1] != cards[1] {
		t.Fatalf("stored card types or layout changed: %+v", got)
	}
	// Legacy pages have no explicit order. New pages append after them.
	if err := tx.Exec("update projects set meta=meta - 'statisticsBoardOrder'").Error; err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"third", "second"} {
		if ok, err := saveStatisticsBoard(ctx, tx, "p", statisticsBoard{ID: id, Name: id, Cards: cards}); !ok || err != nil {
			t.Fatal(err)
		}
	}
	initial := []string{"another", "third", "second"}
	wanted := []string{"second", "another", "third"}
	for _, invalid := range [][]string{{"demo", "third", "second"}, {"overview", "third", "second"}, {"second", "third", "third"}} {
		if _, err := reorderStatisticsBoards(ctx, tx, "p", initial, invalid); !errors.Is(err, errInvalidBoardOrder) {
			t.Fatal("accepted invalid order", invalid, err)
		}
	}
	for range 2 {
		stored, err := reorderStatisticsBoards(ctx, tx, "p", initial, wanted)
		if err != nil || !slices.Equal(stored.Order, wanted) || stored.Boards["another"].Revision != 1 {
			t.Fatal(stored, err)
		}
	}
	if _, err := reorderStatisticsBoards(ctx, tx, "p", initial, []string{"third", "second", "another"}); !errors.Is(err, errBoardOrderConflict) {
		t.Fatal("lost update", err)
	}
	reloaded, err := readStatisticsBoardConfig(ctx, tx, "p", false)
	if err != nil || !slices.Equal(reloaded.Order, wanted) {
		t.Fatal(reloaded, err)
	}
	for _, id := range []string{"second", "third"} {
		if _, err := deleteStatisticsBoard(ctx, tx, "p", id, 1); err != nil {
			t.Fatal(err)
		}
	}
	reloaded, err = readStatisticsBoardConfig(ctx, tx, "p", false)
	if err != nil || !slices.Equal(reloaded.Order, []string{"another"}) {
		t.Fatal(reloaded, err)
	}
	for _, id := range []string{"overview", "demo", "", "bad/path"} {
		if _, err := deleteStatisticsBoard(ctx, tx, "p", id, 1); !errors.Is(err, errInvalidBoardDelete) {
			t.Fatalf("accepted protected or invalid id %q: %v", id, err)
		}
	}
	if _, err := deleteStatisticsBoard(ctx, tx, "p", "another", 0); !errors.Is(err, errInvalidBoardDelete) {
		t.Fatalf("accepted unsaved board: %v", err)
	}
	if _, err := deleteStatisticsBoard(ctx, tx, "p", "another", 2); !errors.Is(err, errBoardRevisionConflict) {
		t.Fatalf("stale delete: %v", err)
	}
	for i := 0; i < 2; i++ {
		remaining, err := deleteStatisticsBoard(ctx, tx, "p", "another", 1)
		if err != nil || len(remaining.Boards) != 1 || remaining.Boards["demo"].Revision != 2 {
			t.Fatalf("delete/retry changed other boards: %+v %v", remaining, err)
		}
	}
	if ok, err := saveStatisticsBoard(ctx, tx, "p", statisticsBoard{ID: "another", Revision: 1, Name: "旧草稿", Cards: cards}); ok || err != nil {
		t.Fatalf("stale save recreated deleted board: %v %v", ok, err)
	}
	var kept int
	if e = tx.Raw("select (meta->>'existing')::int from projects").Scan(&kept).Error; e != nil || kept != 1 {
		t.Fatal("other project metadata changed", e)
	}
}

func TestStatisticsBoardChartKinds(t *testing.T) {
	for _, kind := range []string{"status", "trend", "priority", "heatmap", "unknown"} {
		board := statisticsBoard{ID: "demo", Name: "周会", Cards: []statisticsCard{{ID: "card", Kind: kind, W: 6, H: 7}}}
		if board.valid() != (kind != "unknown") {
			t.Errorf("unexpected validation for %q", kind)
		}
	}
}

func TestOverviewMetricLayout(t *testing.T) {
	b := statisticsBoard{ID: "overview", Name: "概览"}
	for _, kind := range []string{"progress", "releasePlan", "assignment", "bugOwners", "bugRequirements", "backlog", "cycle", "discovery"} {
		b.Cards = append(b.Cards, statisticsCard{ID: kind, Kind: kind, W: 6, H: 7})
	}
	if !b.valid() {
		t.Fatal("the eight metrics must support layout persistence")
	}
	b.Cards = append(b.Cards, statisticsCard{ID: "extra", Kind: "weeklyFlow", W: 6, H: 7}, statisticsCard{ID: "copy", Kind: "progress", W: 6, H: 7})
	if !b.valid() {
		t.Fatal("overview must accept extra library charts and repeat instances")
	}
	b.Cards[1].Kind = "progress"
	if b.valid() {
		t.Fatal("overview requires every default metric")
	}
}

func TestRecommendedStatisticsBoardViews(t *testing.T) {
	view := 2
	b := statisticsBoard{ID: "custom", Name: "周会", Cards: []statisticsCard{{ID: "a", Kind: "taskVolume", W: 6, H: 7, View: &view}}}
	if !b.valid() {
		t.Fatal("custom board must accept the project-wide task status view")
	}
	view = 3
	if b.valid() {
		t.Fatal("unknown view")
	}
}

func TestReviewChartLibraryTemplates(t *testing.T) {
	view := 1
	for _, c := range []statisticsCard{
		{ID: "flow", Kind: "bugDaily", View: &view, W: 6, H: 7},
		{ID: "effort", Kind: "taskEffort", View: &view, W: 6, H: 7},
		{ID: "cycle", Kind: "bugCycle", W: 6, H: 7},
	} {
		if !(statisticsBoard{ID: "custom", Name: "复盘", Cards: []statisticsCard{c}}).valid() {
			t.Errorf("custom board rejected %s", c.Kind)
		}
	}
}

func TestStatisticsCardPreservesExplicitFirstView(t *testing.T) {
	for _, input := range []string{`{"kind":"releasePlan","view":0}`, `{"kind":"releasePlan"}`} {
		var card statisticsCard
		if err := json.Unmarshal([]byte(input), &card); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(card)
		if err != nil {
			t.Fatal(err)
		}
		var before, after map[string]any
		json.Unmarshal([]byte(input), &before)
		json.Unmarshal(raw, &after)
		if before["view"] != after["view"] {
			t.Fatalf("lost view preference: %s -> %s", input, raw)
		}
	}
}
