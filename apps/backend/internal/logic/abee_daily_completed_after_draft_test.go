package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestDailyFactsDeliveryDropsAssignmentCompletedAfterSource(t *testing.T) {
	in := dailyFactsInput()
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("assignment", "todo", "Jory 负责补齐验收表，今天交付。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
	if err != nil {
		t.Fatal(err)
	}
	// Persisted draft predates the actual Task completion. The final GET is
	// authoritative for that uniquely linked assignment, not another LLM run.
	data, _ := json.Marshal(pub.DisplayFacts)
	var facts []repo.AbeeDailyDisplayFact
	if err = json.Unmarshal(data, &facts); err != nil {
		t.Fatal(err)
	}
	sync := facts[0].SyncedAt
	for _, category := range []string{"todo", "plan"} {
		t.Run(category, func(t *testing.T) {
			facts[0].Category = category
			task := AbeeTodoStatusFact{ItemID: "task", SourceMessageID: "om_sync", Status: "done", CompletedAt: sync.Add(time.Minute), CheckedAt: sync.Add(2 * time.Minute)}
			facts[0].Reference = "REQ-1"
			obj := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_sync", Reference: "REQ-1", ObjectType: "requirement", ObjectID: "req"}, Outcome: "verified", Status: "in_progress", CheckedAt: task.CheckedAt}
			raw, err := composeAbeeDailyFactsCard(pub.CardContent, facts, []AbeeTodoStatusFact{task}, []AbeeTodoStatusFact{task}, []repo.AbeeDailyObjectFact{obj})
			if err != nil || len(raw) != 0 {
				t.Fatalf("completed assignment or its orphan status recreated a card: %s %v", raw, err)
			}
		})
	}
}

func TestDailyFactsDeliveryRetainsNewerConflictAndUncertainCompletion(t *testing.T) {
	in := dailyFactsInput()
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("assignment", "todo", "任务虽已完成，但验收复测仍失败，需核对。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
	if err != nil {
		t.Fatal(err)
	}
	sync := pub.DisplayFacts[0].SyncedAt
	for _, tc := range []struct {
		name      string
		completed time.Time
		status    string
	}{
		{"newer conflict", sync.Add(-time.Minute), "done"},
		{"unknown completion time", time.Time{}, "done"},
		{"unverified task", sync.Add(time.Minute), "unverified"},
		{"future completion", sync.Add(3 * time.Minute), "done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := AbeeTodoStatusFact{ItemID: "task", SourceMessageID: "om_sync", Status: tc.status, CompletedAt: tc.completed, CheckedAt: sync.Add(2 * time.Minute)}
			raw, err := composeAbeeDailyFactsCard(pub.CardContent, pub.DisplayFacts, []AbeeTodoStatusFact{task}, nil, nil)
			if err != nil || !strings.Contains(string(raw), "复测仍失败") {
				t.Fatalf("newer or uncertain discussion was lost: %s %v", raw, err)
			}
		})
	}
}

func TestDailyFactsDeliveryKeepsDecisionAndMentionWhenAssignmentCompletes(t *testing.T) {
	in := dailyFactsInput()
	decision := dailyFact("decision", "important_change", "Jory 确认先测 test 再交 QC，未通过不预发。")
	assignment := dailyFact("assignment", "todo", "Jory 负责补齐验收表，今天交付。")
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{decision, assignment}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
	if err != nil {
		t.Fatal(err)
	}
	sync := pub.DisplayFacts[0].SyncedAt
	task := AbeeTodoStatusFact{ItemID: "task", SourceMessageID: "om_sync", Status: "done", CompletedAt: sync.Add(time.Minute), CheckedAt: sync.Add(2 * time.Minute)}
	raw, err := composeAbeeDailyFactsCard(pub.CardContent, pub.DisplayFacts, []AbeeTodoStatusFact{task}, []AbeeTodoStatusFact{task}, nil, map[string]string{"ou_jory": "Jory"})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err = json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	body := card.Elements[0].Text.Content
	if strings.Contains(body, "补齐验收表") || strings.Contains(body, "当前任务：") || !strings.Contains(body, `<at id="ou_jory">Jory</at>`) || !strings.Contains(body, "未通过不预发") || !strings.Contains(body, "**行情范围**") {
		t.Fatalf("completion filter lost the separate decision, formatting or identity: %s", body)
	}
}
