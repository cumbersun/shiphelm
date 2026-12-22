package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/google/uuid"
	larktask "github.com/larksuite/oapi-sdk-go/v3/service/task/v2"
)

type abeeDailyTodoStatusSnapshotFake struct {
	previous []repo.AbeeDailyTodoStatusItem
	staged   []byte
}

func TestAbeeDailyDiscussionAndTodoStatusShareOneCard(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_discussion", ChatID: "oc_group", CreateTime: strconv.FormatInt(start.Add(8*time.Hour).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_author", "user", `{"text":"发布候选版本"}`
	itemID := uuid.NewString()
	item := repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily",
		SourceMessageID: "om_old", RecognizedAt: start.Add(7 * time.Hour), Summary: "核对登录流程", TaskGUID: "task-1", Status: "CREATED"}
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: itemID, Status: "todo"}}}
	jobs := &dailyProcessorJobsFake{}
	intents := &dailyProcessorIntentFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "cli_dev", jobs: jobs,
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}},
		summary: &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_discussion", start.Add(8*time.Hour).Format(time.RFC3339))},
		issuer:  larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
		intents: intents, sender: sender,
		todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}},
			getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-1"), Status: strPtr("done")}}, snapshots: baseline},
	}
	job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal([]byte(intents.content), &card); err != nil || len(card.Elements) != 3 ||
		!strings.Contains(intents.content, "发布候选版本") || !strings.Contains(intents.content, "已完成（Lark 已核实）") ||
		sender.calls != 1 || len(baseline.staged) == 0 {
		t.Fatalf("discussion/status did not share confirmed card: card=%s sends=%d staged=%s err=%v", intents.content, sender.calls, baseline.staged, err)
	}
}

func (f *abeeDailyTodoStatusSnapshotFake) LatestPublishedTodoStatuses(context.Context, repo.AbeeDailySummaryJob) ([]repo.AbeeDailyTodoStatusItem, bool, error) {
	return f.previous, len(f.previous) > 0, nil
}
func (f *abeeDailyTodoStatusSnapshotFake) StageTodoStatusSnapshot(_ context.Context, _ repo.AbeeDailySummaryJob, raw []byte) error {
	f.staged = append([]byte(nil), raw...)
	return nil
}

func TestAbeeDailyZeroMessagesPublishesVerifiedTodoChange(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	itemID := uuid.NewString()
	item := repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily", RecognizedAt: start.Add(time.Hour), Summary: "核对登录流程", TaskGUID: "task-1", Status: "CREATED"}
	getter := &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-1"), Status: strPtr("todo")}}
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: itemID, Status: "todo"}}}
	delivery := &dailyTwoPhaseDeliveryFake{}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "cli_dev", jobs: &dailyProcessorJobsFake{}, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, deliveries: delivery, deliveryClock: "08:30", sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}}, getter: getter, snapshots: baseline}}
	job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if getter.guid != "" || sender.calls != 0 || len(baseline.staged) != 0 || len(delivery.draft.BaseCard) != 0 || delivery.draft.NoPublishReason != repo.AbeeDailyNoMessages {
		t.Fatal("morning draft read task, sent, advanced baseline or lost empty draft")
	}
	// Completion occurs after drafting. Publication reads the new fact, without
	// repeating collection or asking the summary model.
	getter.task.Status = strPtr("done")
	if _, err := p.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || delivery.frozenContent != "" || !strings.Contains(string(delivery.finalSnapshot), `"status":"done"`) {
		t.Fatalf("fresh final=%s sends=%d", delivery.frozenContent, sender.calls)
	}
	baseline.previous[0].Status = "done"
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := p.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || delivery.frozenContent != "" || delivery.quietReason != repo.AbeeDailyNoMessages {
		t.Fatal("unchanged state did not finish quietly")
	}
	getter.task = nil
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if _, err := p.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 0 || delivery.frozenContent != "" || !strings.Contains(string(delivery.finalSnapshot), `"status":"done"`) {
		t.Fatalf("read failure reintroduced historical work or erased comparison state: %s snapshot=%s", delivery.frozenContent, delivery.finalSnapshot)
	}
}

func TestAbeeDailyTodoStatusSendUnknownDoesNotConfirmSnapshot(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	itemID := uuid.NewString()
	item := repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		RunKind: "daily", RecognizedAt: start.Add(time.Hour), Summary: "核对登录流程", TaskGUID: "task-1", Status: "CREATED"}
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: itemID, Status: "todo"}}}
	jobs := &dailyProcessorJobsFake{}
	sender := &dailyProcessorSenderFake{err: errors.New("response lost")}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "cli_dev", jobs: jobs,
		threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}},
		intents: &dailyProcessorIntentFake{}, sender: sender,
		todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}},
			getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-1"), Status: strPtr("done")}}, snapshots: baseline},
	}
	job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil || sender.calls != 1 || len(baseline.staged) == 0 ||
		jobs.finishStatus != "SEND_UNKNOWN" || len(jobs.sentSnapshot) != 0 || len(jobs.noChange) != 0 {
		t.Fatalf("unknown send advanced status baseline: err=%v sends=%d staged=%s finish=%s sent=%s no_change=%s",
			err, sender.calls, baseline.staged, jobs.finishStatus, jobs.sentSnapshot, jobs.noChange)
	}
}

func TestAbeeDailyTodoStatusDebugRequiresMatchingRun(t *testing.T) {
	support := &abeeDailyTodoStatusSupport{
		candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{},
		snapshots: &abeeDailyTodoStatusSnapshotFake{}, debugRunID: "req6493-current",
	}
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		RunKind: "debug", DebugRunID: "req6493-old", LocalDate: time.Now(), WindowEnd: time.Now()}
	if _, err := support.prepare(context.Background(), job); err == nil {
		t.Fatal("stale daily debug run read another TODO campaign")
	}
}

func TestAbeeDailyTodoStatusDoesNotDeferDraftGenerationUntilPublication(t *testing.T) {
	now := time.Now().In(abeeDailyZone)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, abeeDailyZone)
	jobs := &dailyProcessorJobsFake{}
	p := &abeeDailySummaryProcessor{jobs: jobs, deliveryClock: "08:30", todoStatus: &abeeDailyTodoStatusSupport{}}
	job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), RunKind: "daily", WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); jobs.finishCode == "TODO_STATUS_NOT_DUE" {
		t.Fatalf("early job crossed fact-read boundary: finish=%s code=%s phases=%v err=%v", jobs.finishStatus, jobs.finishCode, jobs.phases, err)
	}
}

func TestAbeeDailyTwoPhaseDiscussionDraftUsesFreshCompletionAtDelivery(t *testing.T) {
	start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_discussion", ChatID: "oc_group", CreateTime: strconv.FormatInt(start.Add(8*time.Hour).UnixMilli(), 10)}
	message.Sender.ID, message.Sender.SenderType, message.Body.Content = "ou_author", "user", `{"text":"发布候选版本"}`
	itemID := uuid.NewString()
	item := repo.AbeeTodoItem{ID: itemID, Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily",
		SourceMessageID: "om_old", RecognizedAt: start.Add(7 * time.Hour), Summary: "核对登录流程", TaskGUID: "task-1", Status: "CREATED"}
	baseline := &abeeDailyTodoStatusSnapshotFake{previous: []repo.AbeeDailyTodoStatusItem{{ItemID: itemID, Status: "todo"}}}
	jobs := &dailyProcessorJobsFake{}
	deliveries := &dailyTwoPhaseDeliveryFake{}
	getter := &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-1"), Status: strPtr("todo")}}
	sender := &dailyProcessorSenderFake{messageID: "om_card"}
	p := &abeeDailySummaryProcessor{environment: "test", appID: "cli_dev", jobs: jobs,
		threads:    &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}},
		history:    &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}},
		summary:    &dailySummaryAskerFake{reply: dailyProcessorSummaryReply("om_discussion", start.Add(8*time.Hour).Format(time.RFC3339))},
		issuer:     larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }),
		deliveries: deliveries, deliveryClock: "08:30", sender: sender,
		todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}},
			getter: getter, snapshots: baseline},
	}
	job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group",
		RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
	if err := p.processOne(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if getter.guid != "" || sender.calls != 0 || len(baseline.staged) != 0 || !strings.Contains(string(deliveries.draft.BaseCard), "发布候选版本") {
		t.Fatal("discussion did not become an early isolated draft")
	}
	// Remove the model and collector before delivery: either call would panic.
	p.summary = nil
	p.threads = nil
	getter.task.Status = strPtr("done")
	if _, err := p.deliverNext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls != 1 || !strings.Contains(deliveries.frozenContent, "发布候选版本") || !strings.Contains(deliveries.frozenContent, "已完成（Lark 已核实）") || len(deliveries.finalSnapshot) == 0 {
		t.Fatalf("draft and fresh facts did not share one final card: %s", deliveries.frozenContent)
	}
}

func TestAbeeDailyTodoStatusDebugOrdinaryKeepsGenerationAndFreshSource(t *testing.T) {
	end := time.Now().Add(-5 * time.Minute)
	item := repo.AbeeTodoItem{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "debug", DebugRunID: "current", SourceMessageID: "om_source", RecognizedAt: end.Add(time.Minute), Status: "FULFILLED"}
	generation := 0
	support := &abeeDailyTodoStatusSupport{getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}, debugRunID: "current", ordinaryCandidates: func(g int) abeeTodoStatusCandidatesReader {
		generation = g
		return &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}}
	}}
	joined := end.Add(-time.Hour)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "debug", DebugRunID: "current", WindowEnd: end, GroupScope: "unbound", MembershipGeneration: 4, MembershipJoinedAt: &joined}
	change, err := support.prepare(context.Background(), job)
	if err != nil || generation != 4 || len(change.current) != 1 || change.current[0].SourceMessageID != "om_source" || change.current[0].Status != "fulfilled" {
		t.Fatalf("generation=%d change=%+v err=%v", generation, change, err)
	}
	job.DebugRunID = "foreign"
	if _, err = support.prepare(context.Background(), job); err == nil {
		t.Fatal("foreign campaign accepted")
	}
	job.DebugRunID = "current"
	job.Environment = "production"
	if _, err = support.prepare(context.Background(), job); err == nil {
		t.Fatal("non-test debug accepted")
	}
	job.Environment = "test"
	job.MembershipGeneration = 0
	if _, err = support.prepare(context.Background(), job); err == nil {
		t.Fatal("missing membership generation accepted")
	}
}

// Rolling daily windows have their own stable ID, while task candidates remain
// isolated to the original TODO campaign. A raw prefix match is insufficient.
func TestAbeeDailyRollingFiveMinuteWindowMapsExactTodoCampaign(t *testing.T) {
	end := time.Date(2026, 10, 28, 1, 20, 0, 0, abeeDailyZone)
	support := &abeeDailyTodoStatusSupport{debugRunID: "qc-original", candidates: &abeeTodoStatusCandidatesFake{}, getter: &fakeAbeeTodoTaskGetter{}, snapshots: &abeeDailyTodoStatusSnapshotFake{}}
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", RunKind: "debug", DebugRunID: "qc-original-daily-20261028-0115", WindowStart: end.Add(-5 * time.Minute), WindowEnd: end}
	if _, err := support.prepare(context.Background(), job); err != nil {
		t.Fatalf("exact rolling window rejected: %v", err)
	}
	for _, mutate := range []func(*repo.AbeeDailySummaryJob){
		func(j *repo.AbeeDailySummaryJob) { j.DebugRunID += "-foreign" },
		func(j *repo.AbeeDailySummaryJob) { j.WindowStart = j.WindowStart.Add(time.Second) },
		func(j *repo.AbeeDailySummaryJob) { j.Environment = "prod" },
		func(j *repo.AbeeDailySummaryJob) { j.WindowEnd = j.WindowEnd.Add(time.Minute) },
	} {
		bad := job
		mutate(&bad)
		if _, err := support.prepare(context.Background(), bad); err == nil {
			t.Fatalf("foreign/mismatched rolling job accepted: %+v", bad)
		}
	}
}

// Reproduces real 07:40 debug's status-only draft: there are no selected
// discussion facts, so legacy status rendering used to bypass first-observation
// filtering. Assert the whole draft/claim/freeze/send boundary, not just layout.
func TestDailyQuietStatusOnlyDraftDoesNotPublishInitialOrQueueInventory(t *testing.T) {
	for _, old := range []string{"", "queued", "done"} {
		t.Run("prior_"+old, func(t *testing.T) {
			start := time.Date(2026, 10, 19, 0, 0, 0, 0, abeeDailyZone)
			id := uuid.NewString()
			item := repo.AbeeTodoItem{ID: id, Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily", RecognizedAt: start.Add(time.Hour), Summary: "旧视频跟进任务", TaskGUID: "task-inventory", Status: "CREATED"}
			baseline := &abeeDailyTodoStatusSnapshotFake{}
			if old != "" {
				baseline.previous = []repo.AbeeDailyTodoStatusItem{{ItemID: id, Status: old}}
			}
			delivery := &dailyTwoPhaseDeliveryFake{}
			sender := &dailyProcessorSenderFake{messageID: "om_reopened_only"}
			p := &abeeDailySummaryProcessor{environment: "test", appID: "cli_dev", jobs: &dailyProcessorJobsFake{}, threads: &dailyProcessorThreadsFake{abeeDailyThreadIndexFake: abeeDailyThreadIndexFake{ready: true}}, history: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, deliveries: delivery, deliveryClock: "08:30", sender: sender, todoStatus: &abeeDailyTodoStatusSupport{candidates: &abeeTodoStatusCandidatesFake{items: []repo.AbeeTodoItem{item}}, getter: &fakeAbeeTodoTaskGetter{task: &larktask.Task{Guid: strPtr("task-inventory"), Status: strPtr("todo")}}, snapshots: baseline}}
			job := repo.AbeeDailySummaryJob{ID: uuid.NewString(), Environment: "test", AppID: "cli_dev", ChatID: "oc_group", RunKind: "daily", LocalDate: start, WindowStart: start, WindowEnd: start.AddDate(0, 0, 1), AttemptCount: 1}
			if e := p.processOne(context.Background(), job); e != nil {
				t.Fatal(e)
			}
			if _, e := p.deliverNext(context.Background()); e != nil {
				t.Fatal(e)
			}
			want := 0
			if old == "done" {
				want = 1
			}
			if sender.calls != want {
				t.Fatalf("initial/queue inventory sent a card, or genuine reopen lost: sends=%d want=%d", sender.calls, want)
			}
			if old != "done" && (delivery.frozenContent != "" || !strings.Contains(string(delivery.finalSnapshot), `"status":"todo"`)) {
				t.Fatal("quiet baseline was not frozen without send")
			}
		})
	}
}
