package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

func TestDailySameTitleTaskRowsCarryTheirActualAssignees(t *testing.T) {
	end := time.Now().Add(-time.Minute)
	scope := AbeeTodoStatusScope{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "daily", WindowEnd: end}
	rows := &abeeTodoStatusCandidatesFake{}
	getter := &abeeTodoStatusTaskGetterFake{tasks: map[string]*larktask.Task{}}
	owners := []string{"ou_vivienne", "ou_sally"}
	for i, id := range []string{"one", "two"} {
		rows.items = append(rows.items, repo.AbeeTodoItem{ID: id, Environment: scope.Environment, AppID: scope.AppID, ChatID: scope.ChatID, RunKind: scope.RunKind, SourceMessageID: "om_" + id, SourceURL: "https://applink.larksuite.com/client/chat/open?openChatId=oc_group&position=" + id, Summary: "补齐联调样例", AssigneeOpenID: "ou_stale_local", Status: "CREATED", TaskGUID: "guid_" + id, RecognizedAt: end.Add(-time.Minute)})
		getter.tasks["guid_"+id] = &larktask.Task{Guid: strPtr("guid_" + id), Status: strPtr("todo"), Members: []*larktask.Member{
			{Id: strPtr(owners[i]), Role: strPtr("assignee"), Type: strPtr("user")},
			{Id: strPtr("ou_follower"), Role: strPtr("follower"), Type: strPtr("user")},
		}}
	}
	facts, err := CollectAbeeTodoStatusFacts(context.Background(), rows, getter, scope, end.Add(time.Minute), 10)
	if err != nil {
		t.Fatal(err)
	}
	base, err := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: end, WindowStart: end.Add(-10 * time.Minute), WindowEnd: end})
	if err != nil {
		t.Fatal(err)
	}
	card, err := composeAbeeDailyFactsCard(base, nil, nil, facts, nil, map[string]string{"ou_vivienne": "Vivienne-PMO-LDT", "ou_sally": "SallyS-Codrive-QC-RDJ"})
	if err != nil {
		t.Fatal(err)
	}
	var parsed abeeDailyCard
	if err := json.Unmarshal(card, &parsed); err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(parsed.Elements[0].Text.Content, "\n") {
		if i >= len(owners) || !strings.Contains(line, `<at id="`+owners[i]+`">`) || !strings.Contains(line, "position="+rows.items[i].ID) {
			t.Fatalf("same-title row lost exact assignee/source: %s", line)
		}
	}
	if strings.Contains(string(card), "ou_stale_local") || strings.Contains(string(card), "ou_follower") {
		t.Fatal("stale local owner or follower was presented as current assignee")
	}
	named := repo.AbeeDailyDisplayFact{Key: "one", Category: "todo", Title: "核对样例", Conclusion: "@Vivienne-PMO-LDT 补齐联调样例。", SourceMessageIDs: []string{"om_one"}, SourceURL: rows.items[0].SourceURL, SyncedAt: end}
	card, err = composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{named}, facts[:1], nil, nil, map[string]string{"ou_vivienne": "Vivienne-PMO-LDT"})
	if err != nil || strings.Count(string(card), "ou_vivienne") != 1 {
		t.Fatalf("existing assignee mention was lost or duplicated: %s %v", card, err)
	}
	legacy, err := appendAbeeDailyTodoStatusCard(nil, end, scope.ChatID, facts)
	if err != nil || !strings.Contains(string(legacy), "ou_vivienne") || !strings.Contains(string(legacy), "ou_sally") {
		t.Fatalf("status-only card lost exact assignees: %s %v", legacy, err)
	}
	// A plan can share a task source, but this request must not add an owner
	// mention to another category or guess one after an incomplete remote GET.
	for _, category := range []string{"plan", "blocker", "important_change"} {
		row := repo.AbeeDailyDisplayFact{Key: "scope", Category: category, Title: "排期", Conclusion: "保留最终排期。", SourceMessageIDs: []string{"om_one"}, SourceURL: rows.items[0].SourceURL, SyncedAt: end}
		card, err = composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{row}, facts[:1], nil, nil)
		if err != nil || strings.Contains(string(card), "<at") {
			t.Fatalf("non-todo category gained task assignee: %s %v", card, err)
		}
	}
	getter.tasks["guid_one"].Members = nil
	getter.tasks["guid_two"].Members[0].Id = strPtr(`ou_bad"><at id="ou_injected`)
	facts, err = CollectAbeeTodoStatusFacts(context.Background(), rows, getter, scope, end.Add(time.Minute), 10)
	if err != nil {
		t.Fatal(err)
	}
	card, err = composeAbeeDailyFactsCard(base, nil, nil, facts, nil)
	if err != nil || strings.Contains(string(card), "<at") {
		t.Fatalf("missing or malformed assignee produced a mention: %s %v", card, err)
	}
}

func TestDailyTodoAssigneesAppearAfterTitleAcrossCardPaths(t *testing.T) {
	now := time.Now()
	base, err := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: now, WindowStart: now.Add(-10 * time.Minute), WindowEnd: now})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"ou_vivienne": "Vivienne-PMO-LDT", "ou_sally": "SallyS-Codrive-QC-RDJ"}
	tasks := []AbeeTodoStatusFact{
		{ItemID: "one", SourceMessageID: "om_one", Summary: "补齐回滚用例", Status: "todo", CheckedAt: now, AssigneeOpenIDs: []string{"ou_vivienne"}},
		{ItemID: "two", SourceMessageID: "om_two", Summary: "补齐回滚用例", Status: "todo", CheckedAt: now, AssigneeOpenIDs: []string{"ou_sally"}},
	}
	for _, variant := range []string{"independent", "matched", "existing_mention", "title_contains_colon", "legacy"} {
		t.Run(variant, func(t *testing.T) {
			local := append([]AbeeTodoStatusFact(nil), tasks...)
			heading := "补齐回滚用例"
			if variant == "title_contains_colon" {
				heading = "回滚：补齐验收用例"
				for i := range local {
					local[i].Summary = heading
				}
			}
			var raw []byte
			var e error
			if variant == "legacy" {
				raw, e = appendAbeeDailyTodoStatusCard(nil, now, "oc_group", local)
			} else {
				var facts []repo.AbeeDailyDisplayFact
				var matched, changed []AbeeTodoStatusFact
				changed = local
				if variant == "matched" || variant == "existing_mention" {
					facts = []repo.AbeeDailyDisplayFact{{Key: "one", Category: "todo", Title: heading, Conclusion: "补齐验收记录。", SourceMessageIDs: []string{"om_one"}, SyncedAt: now}}
					if variant == "existing_mention" {
						facts[0].Conclusion = "@Vivienne-PMO-LDT 补齐验收记录。"
					}
					matched = local[:1]
					changed = nil
				}
				raw, e = composeAbeeDailyFactsCard(base, facts, matched, changed, nil, names)
			}
			if e != nil {
				t.Fatal(e)
			}
			var card abeeDailyCard
			if e = json.Unmarshal(raw, &card); e != nil {
				t.Fatal(e)
			}
			var lines []string
			for _, el := range card.Elements {
				for _, line := range strings.Split(el.Text.Content, "\n") {
					if strings.Contains(line, "<at id=") {
						lines = append(lines, line)
					}
				}
			}
			want := 2
			if variant == "matched" || variant == "existing_mention" {
				want = 1
			}
			if len(lines) != want {
				t.Fatalf("wanted %d owner rows, got %d: %s", want, len(lines), raw)
			}
			for i, line := range lines {
				titleAt := strings.Index(line, heading)
				ownerAt := strings.Index(line, `<at id="`+local[i].AssigneeOpenIDs[0]+`">`)
				if titleAt < 0 || ownerAt <= titleAt+len(heading) || strings.Count(line, "<at id=") != 1 {
					t.Fatalf("owner must follow title once in row body: %s", line)
				}
				if variant != "legacy" && !strings.HasPrefix(line, "· **"+heading+"**：") {
					t.Fatalf("short title formatting changed: %s", line)
				}
			}
		})
	}
}
