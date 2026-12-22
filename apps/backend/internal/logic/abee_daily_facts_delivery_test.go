package logic

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
	"strings"
	"testing"
	"time"
)

func TestDailyFactsFinalDeliveryUsesUnifiedLayout(t *testing.T) {
	in := dailyFactsInput()
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "本期仅支持手动开关。"), dailyFact("plan", "plan", "周五提测。"), dailyFact("follow", "todo", "请 Theta-RC-PRCM 补齐回归记录。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), r, map[string]string{"ou_theta": "Theta-RC-PRCM"})
	if err != nil {
		t.Fatal(err)
	}
	j := repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
	sources, complete := freezeDailyBodySources(in.Messages, 128)
	f := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", SourceMessageID: "om_independent", RecognizedAt: in.WindowStart, Summary: "独立回归任务", TaskGUID: "task_live", Status: "CREATED"}}}
	// An independent row needs an actual published-state transition, not the
	// first inventory of an unrelated task.
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: rows.items[0].ID, Status: "done"}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: in.ChatID}}, chatItems: in.Messages}, deliveries: f, sender: sender, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task_live"), Status: strPtr("todo")}}, snapshots: baseline}}
	prepared.BodySources, prepared.BodySourcesComplete = sources, complete
	if err = p.stageDailyDraft(context.Background(), j, prepared, ""); err != nil {
		t.Fatal(err)
	}
	// Exercise the actual persisted JSON boundary before final composition.
	rawDraft, _ := json.Marshal(f.claim.Draft)
	f.claim.Draft = repo.AbeeDailyDeliveryDraft{}
	if err = json.Unmarshal(rawDraft, &f.claim.Draft); err != nil {
		t.Fatal(err)
	}
	if _, err = p.deliverDailyDraft(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 {
		t.Fatal("final card not sent")
	}
	for _, want := range []string{"【重要变化】", "【计划】", "【待办】", "**行情范围**", "**独立回归任务**", `<at id="ou_theta">Theta-RC-PRCM</at>`, "核实", "14:20"} {
		var finalCard abeeDailyCard
		_ = json.Unmarshal([]byte(f.frozenContent), &finalCard)
		if !strings.Contains(finalCard.Elements[0].Text.Content, want) {
			t.Errorf("final card missing %q: %s", want, f.frozenContent)
		}
	}
	for _, bad := range []string{"本群 TODO 状态变化", "原消息](", "Codrive 当前状态（以发送前核实为准）"} {
		if strings.Contains(f.frozenContent, bad) {
			t.Errorf("legacy section survived: %s", f.frozenContent)
		}
	}
}

func TestDailyFactsComposerPreservesScopeNoticeEmphasisAndObjectLink(t *testing.T) {
	input := dailyFactsInput()
	input.trustedObjectOrigin = "https://codrive.example"
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-7266", URL: "https://codrive.example/project-space/requirements/verified"}}
	fact := dailyFact("scope", "important_change", "仅移动端生效，Web 不变。")
	fact.Reference = "REQ-7266"
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{fact}), input, nil)
	if err != nil {
		t.Fatal(err)
	}
	result.InputWarnings = []string{"资料未完整取得"}
	publication, err := PrepareAbeeDailyPublication("2026-10-21", input.ChatID, []byte("[]"), result)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := composeAbeeDailyFactsCard(publication.CardContent, publication.DisplayFacts, nil, nil, nil)
	if err != nil {
		t.Fatalf("known facts with an evidence scope notice were blocked: %v", err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	if len(card.Elements) != 3 || !strings.Contains(card.Elements[0].Text.Content, "**[行情范围](https://codrive.example/project-space/requirements/verified)**") || !strings.Contains(card.Elements[1].Text.Content, "信息范围") || !strings.Contains(card.Elements[2].Text.Content, "核实时刻") {
		t.Fatalf("final card lost its link, emphasis, scope notice or footer: %s", raw)
	}
	card.Elements[1].Text.Content = "未验证的额外正文"
	invalid, _ := json.Marshal(card)
	if _, err := composeAbeeDailyFactsCard(invalid, publication.DisplayFacts, nil, nil, nil); err == nil {
		t.Fatal("unrecognized third card element was accepted")
	}
}

func TestDailyFactsComposerDoesNotGuessSameSourceOrLoseClaims(t *testing.T) {
	in := dailyFactsInput()
	facts := []abeeDailyFact{dailyFact("a", "todo", "负责人确认回归失败，范围仅移动端。"), dailyFact("b", "todo", "另一项独立工作仍待处理。")}
	r, err := parseAbeeDailyMarkdown(dailyFactsReply(facts), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), r)
	if err != nil {
		t.Fatal(err)
	}
	task := AbeeTodoStatusFact{ItemID: "task", SourceMessageID: "om_sync", Summary: "同源任务", Status: "todo", CheckedAt: in.WindowEnd, CompletedAt: in.WindowStart.Add(15 * time.Hour)}
	object := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_sync", Reference: "REQ-123", ObjectType: "requirement", ObjectID: "req-uuid"}, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: in.WindowEnd, BusinessStateChanged: true}
	raw, err := composeAbeeDailyFactsCard(p.CardContent, p.DisplayFacts, []AbeeTodoStatusFact{task}, []AbeeTodoStatusFact{task}, []repo.AbeeDailyObjectFact{object})
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"范围仅移动端", "另一项独立工作", "同源任务", "REQ-123", "【待办】"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q: %s", want, text)
		}
	}
	if strings.Count(text, "当前任务：") != 0 {
		t.Fatal("ambiguous same-source task attached to one of multiple claims")
	}
	if strings.Contains(text, "Codrive 当前状态（") || strings.Contains(text, "原消息](") {
		t.Fatal("legacy status block or source jump returned")
	}
}

func TestDailyFactsTerminalOnlyDraftDoesNotPublishButKeepsSnapshot(t *testing.T) {
	in := dailyFactsInput()
	j := repo.AbeeDailySummaryJob{ID: "quiet", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
	f := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "daily", SourceMessageID: "om_independent", RecognizedAt: in.WindowStart, Summary: "独立回归任务", TaskGUID: "task_live", Status: "CREATED"}}}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: in.ChatID}}}, deliveries: f, sender: sender, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task_live"), Status: strPtr("done")}}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}}
	if err := p.stageDailyDraft(context.Background(), j, AbeeDailyPreparedPublication{Outcome: "no_change", StateSnapshot: []byte(`[]`), PreviousStateSnapshot: []byte(`[]`)}, repo.AbeeDailyNoMessages); err != nil {
		t.Fatal(err)
	}
	if _, err := p.deliverDailyDraft(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || strings.Contains(f.frozenContent, "独立回归任务") || !strings.Contains(string(f.finalSnapshot), `"status":"done"`) {
		t.Fatal(f.frozenContent)
	}
}

func TestDailyFactsDebugDeliveryIncludesTaskRecognizedAfterCollection(t *testing.T) {
	for _, tc := range []struct{ status, category string }{{"CREATED", "todo"}, {"FULFILLED", "todo"}, {"CREATED", "plan"}, {"FULFILLED", "plan"}} {
		t.Run(tc.status+"_"+tc.category, func(t *testing.T) {
			status := tc.status
			in := dailyFactsInput()
			r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("follow", tc.category, "补齐回归记录。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			prepared, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), r)
			if err != nil {
				t.Fatal(err)
			}
			j := repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "debug", DebugRunID: "joint-run", LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}
			sources, complete := freezeDailyBodySources(in.Messages, 128)
			f := &dailyTwoPhaseDeliveryFake{}
			sender := &dailyProcessorSenderFake{messageID: "om_card"}
			rows := &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{{ID: "11111111-1111-4111-8111-111111111111", Environment: "test", AppID: "app", ChatID: in.ChatID, RunKind: "debug", DebugRunID: "joint-run", SourceMessageID: "om_sync", RecognizedAt: in.WindowEnd.Add(time.Minute), Summary: "独立回归任务", TaskGUID: "task_live", Status: status}}}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "app", jobs: &dailyProcessorJobsFake{}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: in.ChatID}}, chatItems: in.Messages}, deliveries: f, sender: sender, deliveryClock: "08:30", queuedDebug: true, todoStatus: &abeeDailyTodoStatusSupport{candidates: rows, getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task_live"), Status: strPtr("done")}}, snapshots: &abeeDailyTodoStatusSnapshotFake{}, debugRunID: "joint-run"}}
			prepared.BodySources, prepared.BodySourcesComplete = sources, complete
			if err = p.stageDailyDraft(context.Background(), j, prepared, ""); err != nil {
				t.Fatal(err)
			}
			if _, err = p.deliverDailyDraft(context.Background()); err != nil {
				t.Fatal(err)
			}
			if sender.calls != 1 {
				t.Fatal("final card not sent")
			}
			wantStatus := "当前任务：已完成（Lark 已核实）"
			if status == "FULFILLED" {
				wantStatus = "当前任务：创建前已完成（未创建 Lark 任务）"
			}
			for _, want := range []string{wantStatus, "核实", "14:20"} {
				if !strings.Contains(f.frozenContent, want) {
					t.Errorf("final card missing %q: %s", want, f.frozenContent)
				}
			}
			if strings.Count(f.frozenContent, "当前任务：") != 1 {
				t.Fatal(f.frozenContent)
			}
			for _, bad := range []string{"本群 TODO 状态变化", "原消息](", "Codrive 当前状态（以发送前核实为准）"} {
				if strings.Contains(f.frozenContent, bad) {
					t.Errorf("legacy section survived: %s", f.frozenContent)
				}
			}

		})
	}
}

func TestDailyFactsComposerDoesNotReintroduceTerminalTasks(t *testing.T) {
	for _, status := range []string{"done", "fulfilled", "cancelled"} {
		t.Run(status, func(t *testing.T) {
			in := dailyFactsInput()
			result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("scope", "important_change", "本期仅移动端。")}), in, nil)
			if err != nil {
				t.Fatal(err)
			}
			publication, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), result)
			if err != nil {
				t.Fatal(err)
			}
			task := AbeeTodoStatusFact{ItemID: "ended", SourceMessageID: "om_ended", Summary: "无后续影响的终态任务", Status: status, CheckedAt: in.WindowEnd}
			raw, err := composeAbeeDailyFactsCard(publication.CardContent, publication.DisplayFacts, nil, []AbeeTodoStatusFact{task}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), task.Summary) || !strings.Contains(string(raw), "本期仅移动端") {
				t.Fatalf("terminal task reintroduced or valid fact lost: %s", raw)
			}
			base, _ := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd})
			raw, err = composeAbeeDailyFactsCard(base, nil, nil, []AbeeTodoStatusFact{task}, nil)
			if err != nil || len(raw) != 0 {
				t.Fatalf("terminal-only delta must not create a card: %s %v", raw, err)
			}
		})
	}
}

func TestDailyFactsComposerDoesNotReintroduceTerminalCodriveObjects(t *testing.T) {
	for _, tc := range []struct{ kind, status string }{{"requirement", "completed"}, {"requirement", "terminated"}, {"work_item", "completed"}, {"work_item", "done"}, {"work_item", "cancelled"}} {
		t.Run(tc.kind+tc.status, func(t *testing.T) {
			in := dailyFactsInput()
			base, _ := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: in.WindowStart, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd})
			obj := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{SourceMessageID: "om_end", Reference: "REQ-ended", ObjectType: tc.kind, ObjectID: "ended"}, Outcome: "verified", Status: tc.status, CheckedAt: in.WindowEnd}
			raw, err := composeAbeeDailyFactsCard(base, nil, nil, nil, []repo.AbeeDailyObjectFact{obj})
			if err != nil || len(raw) != 0 {
				t.Fatalf("terminal object alone was reintroduced: %s %v", raw, err)
			}
			obj.Outcome = "permission_denied"
			fact := repo.AbeeDailyDisplayFact{Key: "current", Category: "todo", Title: "当前待核事项", Conclusion: "需确认状态。", Reference: obj.Reference, SourceMessageIDs: []string{obj.SourceMessageID}, SyncedAt: in.WindowEnd}
			raw, err = composeAbeeDailyFactsCard(base, []repo.AbeeDailyDisplayFact{fact}, nil, nil, []repo.AbeeDailyObjectFact{obj})
			if err != nil || !strings.Contains(string(raw), "未核实") {
				t.Fatalf("failed check was mistaken for verified terminal: %s %v", raw, err)
			}
		})
	}
}

func TestDailyFactsMergedAssignmentsKeepOneCheckedRow(t *testing.T) {
	in := dailyFactsInput()
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("merged", "todo", "核对 Android 断网、超时及连点三项，分别记录结果。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), r)
	if err != nil {
		t.Fatal(err)
	}
	p.DisplayFacts[0].SourceMessageIDs = []string{"om_a", "om_b", "om_c"}
	tasks := []AbeeTodoStatusFact{}
	for _, id := range []string{"a", "b", "c"} {
		tasks = append(tasks, AbeeTodoStatusFact{ItemID: id, SourceMessageID: "om_" + id, Summary: "独立状态" + id, Status: "todo", CheckedAt: in.WindowEnd})
	}
	for _, scenario := range []string{"uniform", "mixed", "same-source", "different-check"} {
		tasks[1].Status = "todo"
		tasks[1].SourceMessageID = "om_b"
		tasks[1].CheckedAt = in.WindowEnd
		switch scenario {
		case "mixed":
			tasks[1].Status = "done"
		case "same-source":
			tasks[1].SourceMessageID = "om_a"
		case "different-check":
			tasks[1].CheckedAt = in.WindowEnd.Add(time.Minute)
		}
		raw, err := composeAbeeDailyFactsCard(p.CardContent, p.DisplayFacts, tasks, tasks, nil)
		if err != nil {
			t.Fatal(err)
		}
		var card abeeDailyCard
		if err := json.Unmarshal(raw, &card); err != nil {
			t.Fatal(err)
		}
		body := card.Elements[0].Text.Content
		if scenario == "uniform" && (strings.Contains(body, "独立状态") || !strings.Contains(body, "3 项任务均未完成")) {
			t.Fatalf("same-status assignments expanded again: %s", body)
		}
		if scenario != "uniform" && (!strings.Contains(body, "独立状态a") || strings.Contains(body, "3 项任务均未完成")) {
			t.Fatalf("mixed states were hidden: %s", body)
		}
	}
}

func TestDailyFactsDoesNotRepeatLocalQueueForSelectedDiscussion(t *testing.T) {
	in := dailyFactsInput()
	r, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("schedule", "plan", "10月30日15:00提测、17:00验收。"), dailyFact("check", "todo", "Jory核对列名和筛选条件，提交一份验收结果。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-21", in.ChatID, []byte(`[]`), r)
	if err != nil {
		t.Fatal(err)
	}
	queued := AbeeTodoStatusFact{ItemID: "queued-item", SourceMessageID: "om_sync", Summary: "重复的内部排队任务", Status: "queued", CheckedAt: time.Now(), InitialObservation: true}
	raw, err := composeAbeeDailyFactsCard(p.CardContent, p.DisplayFacts, []AbeeTodoStatusFact{queued}, []AbeeTodoStatusFact{queued}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err = json.Unmarshal(raw, &card); err != nil {
		t.Fatal(err)
	}
	body := card.Elements[0].Text.Content
	if strings.Contains(body, "重复的内部排队任务") || strings.Contains(body, "本地排队") || !strings.Contains(body, "Jory核对列名") || !strings.Contains(body, "15:00") {
		t.Fatalf("business handoff repeated internal queue or lost action: %s", body)
	}
}
