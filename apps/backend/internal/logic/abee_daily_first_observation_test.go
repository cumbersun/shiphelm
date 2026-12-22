package logic

import (
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestDailyFactsFirstObservationDoesNotPublishUnselectedBacklog(t *testing.T) {
	for _, status := range []string{"todo", "queued", "unverified", "cancel_pending"} {
		t.Run(status, func(t *testing.T) {
			in := dailyFactsInput()
			result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("selected", "todo", "核对本轮导出范围。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			publication, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
			if err != nil {
				t.Fatal(err)
			}
			selected := AbeeTodoStatusFact{ItemID: "11111111-1111-4111-8111-111111111111", SourceMessageID: "om_sync", Summary: "本轮任务", Status: "todo", CheckedAt: in.WindowEnd}
			backlog := AbeeTodoStatusFact{ItemID: "22222222-2222-4222-8222-222222222222", SourceMessageID: "om_old", Summary: "上周未入选的历史任务", Status: status, CheckedAt: in.WindowEnd}
			current := []AbeeTodoStatusFact{selected, backlog}
			changes, snapshot, err := DiffAbeeTodoStatusFacts(current, nil)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := composeAbeeDailyFactsCard(publication.CardContent, publication.DisplayFacts, current, changes, nil)
			if err != nil || strings.Contains(string(raw), backlog.Summary) || !strings.Contains(string(raw), "核对本轮导出范围") || strings.Count(string(raw), "当前任务：") != 1 {
				t.Fatalf("first observation bypassed selection: %s %v", raw, err)
			}
			var baseline []repo.AbeeDailyTodoStatusItem
			if err := json.Unmarshal(snapshot, &baseline); err != nil || len(baseline) != 2 {
				t.Fatalf("unpublished baseline was lost: %s %v", snapshot, err)
			}
			next, _, err := DiffAbeeTodoStatusFacts(current, baseline)
			if err != nil || len(next) != 0 {
				t.Fatalf("unchanged backlog reappeared: %+v %v", next, err)
			}
		})
	}
}

func TestDailyFactsFirstObservationAloneDoesNotCreateCard(t *testing.T) {
	in := dailyFactsInput()
	base, _ := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd})
	task := AbeeTodoStatusFact{ItemID: "22222222-2222-4222-8222-222222222222", SourceMessageID: "om_old", Summary: "上周未入选的历史任务", Status: "todo", CheckedAt: in.WindowEnd}
	changes, _, err := DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{task}, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := composeAbeeDailyFactsCard(base, nil, []AbeeTodoStatusFact{task}, changes, nil)
	if err != nil || len(raw) != 0 {
		t.Fatalf("initial status inventory created an empty-window card: %s %v", raw, err)
	}
}

func TestDailyFactsPreviouslyPublishedReopenedTaskStillAppears(t *testing.T) {
	in := dailyFactsInput()
	base, _ := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd})
	task := AbeeTodoStatusFact{ItemID: "22222222-2222-4222-8222-222222222222", SourceMessageID: "om_old", Summary: "已确认重开的历史任务", Status: "todo", CheckedAt: in.WindowEnd}
	changes, _, err := DiffAbeeTodoStatusFacts([]AbeeTodoStatusFact{task}, []repo.AbeeDailyTodoStatusItem{{ItemID: task.ItemID, Status: "done"}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := composeAbeeDailyFactsCard(base, nil, []AbeeTodoStatusFact{task}, changes, nil)
	if err != nil || !strings.Contains(string(raw), task.Summary) {
		t.Fatalf("verified reopening was lost: %s %v", raw, err)
	}
}
