package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestCollectAbeeTodoWindowSeparatesOldThreadContext(t *testing.T) {
	start, end := todoEvidenceWindow()
	root := todoEvidenceMessage("om_root", "REQ-6493 登录问题")
	root.CreateTime = "1792292400000"
	root.ThreadID = "omt_old"
	reply := todoEvidenceMessage("om_reply", "这个我明天处理")
	reply.ThreadID = "omt_old"
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_old": {root, reply}}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, KnownThreadIDs: []string{"omt_old"}, MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	clock := func() time.Time { return end.Add(time.Minute) }
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock)
	if err != nil || len(evidence.Sources) != 1 || evidence.Sources[0].Handle != "om_reply" || len(evidence.ContextSources) != 1 || evidence.ContextSources[0].Handle != "om_root" {
		t.Fatalf("window evidence=%+v err=%v", evidence, err)
	}
}

func TestCollectAbeeTodoWindowRequiresCompleteResourceDownload(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoResourceMessage("om_image", "image", `{"image_key":"img_1"}`)
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	clock := func() time.Time { return end.Add(time.Minute) }
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock); err == nil || len(evidence.Sources) != 0 {
		t.Fatalf("unread image became complete window: %+v %v", evidence, err)
	}
	input.ResourceLookup = abeeTodoResourceLookupFake{}
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock)
	if err != nil || len(evidence.Sources) != 1 || len(evidence.Resources) != 1 {
		t.Fatalf("fully read image absent from frozen window: %+v %v", evidence, err)
	}
	input.ResourceLookup = abeeTodoResourceLookupFake{failKey: "img_1"}
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock); err == nil || len(evidence.Sources) != 0 {
		t.Fatalf("download failure returned partial window: %+v %v", evidence, err)
	}
}

func TestCollectAbeeTodoWindowRejectsFutureEndBeforeReading(t *testing.T) {
	start, end := todoEvidenceWindow()
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, func() time.Time { return end.Add(-time.Second) }); err == nil || len(evidence.Sources) != 0 || reader.chatReads != 0 {
		t.Fatalf("unfinished window was treated as complete: evidence=%+v reads=%d err=%v", evidence, reader.chatReads, err)
	}
}

type abeeTodoForwardReader struct {
	*abeeDailyHistoryFake
	contents []larkopenapi.ChatMessage
	err      error
}

func (f *abeeTodoForwardReader) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return f.contents, f.err
}

func TestCollectAbeeTodoWindowKeepsForeignForwardAsContextOnly(t *testing.T) {
	start, end := todoEvidenceWindow()
	parent := todoEvidenceMessage("om_forward", "转发旧安排，具体见下文")
	parent.MsgType = "merge_forward"
	child := todoEvidenceMessage("om_child", "请明天完成旧任务")
	child.ChatID = "oc_other"
	child.CreateTime = millis(start.Add(-24 * time.Hour).UnixMilli())
	child.UpperMessageID = parent.MessageID
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{parent},
	}, contents: []larkopenapi.ChatMessage{parent, child}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	clock := func() time.Time { return end.Add(time.Minute) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock)
	if err != nil || len(evidence.Sources) != 1 || len(evidence.ContextSources) != 1 || !evidence.ContextSources[0].FromOtherChat {
		t.Fatalf("forward context=%+v err=%v", evidence, err)
	}
	reader.err = errors.New("forward page unavailable")
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock); err == nil || len(evidence.Sources) != 0 {
		t.Fatalf("unreadable forward became complete evidence: %+v, %v", evidence, err)
	}
}

func TestCollectAbeeTodoWindowFailsClosedOnMissingCoverageOrPartialThread(t *testing.T) {
	start, end := todoEvidenceWindow()
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, threadError: errors.New("next page failed")}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, KnownThreadIDs: []string{"omt_old"}, MembershipMaxAge: 5 * time.Minute}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	clock := func() time.Time { return end.Add(time.Minute) }
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock); err == nil || len(evidence.Sources) != 0 || reader.chatReads != 0 {
		t.Fatalf("unknown coverage became zero TODO: evidence=%+v reads=%d err=%v", evidence, reader.chatReads, err)
	}
	input.CoverageComplete = true
	if evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock); err == nil || len(evidence.Sources) != 0 {
		t.Fatalf("partial thread became zero TODO: evidence=%+v err=%v", evidence, err)
	}
}

type abeeTodoMembershipSequence struct{ reads int }

func (f *abeeTodoMembershipSequence) Status(context.Context, string, string, string, time.Time, time.Duration) (repo.AbeeGroupMembershipStatus, error) {
	f.reads++
	if f.reads == 1 {
		return repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}, nil
	}
	return repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 4}, nil
}

func TestCollectAbeeTodoWindowRejectsRejoinDuringRead(t *testing.T) {
	start, end := todoEvidenceWindow()
	reply := todoEvidenceMessage("om_reply", "我明天处理")
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{reply}}
	membership := &abeeTodoMembershipSequence{}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	clock := func() time.Time { return end.Add(time.Minute) }
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, clock)
	if err == nil || len(evidence.Sources) != 0 || membership.reads != 2 {
		t.Fatalf("rejoined group kept old evidence: evidence=%+v reads=%d err=%v", evidence, membership.reads, err)
	}
}

func TestCollectAbeeTodoWindowDoesNotHideRecalledSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_recalled", "我明天处理")
	message.Deleted = true
	message.UpdateTime = "1792380000000"
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	clock := func() time.Time { return end.Add(time.Minute) }
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, input, clock)
	if err == nil || len(evidence.Sources) != 0 {
		t.Fatalf("recalled source was silently removed: evidence=%+v err=%v", evidence, err)
	}
}

type abeeTodoThreadIndexFake struct {
	ready      bool
	known      []string
	remembered []string
	marked     bool
	cursor     time.Time
	markEnd    time.Time
}

func (f *abeeTodoThreadIndexFake) BackfillCursor(_ context.Context, _, _, _ string, _ int, baseline time.Time) (time.Time, error) {
	if !f.cursor.IsZero() {
		return f.cursor, nil
	}
	return baseline, nil
}

func (f *abeeTodoThreadIndexFake) CoverageReady(context.Context, string, string, string, int, time.Time, time.Time) (bool, error) {
	return f.ready, nil
}
func (f *abeeTodoThreadIndexFake) KnownThreadIDs(context.Context, string, string, string, int) ([]string, error) {
	return f.known, nil
}
func (f *abeeTodoThreadIndexFake) Remember(_ context.Context, _, _, _ string, _ int, ids []string) error {
	f.remembered = append([]string(nil), ids...)
	return nil
}
func (f *abeeTodoThreadIndexFake) MarkCovered(_ context.Context, _, _, _ string, _ int, _, end time.Time) error {
	f.marked = true
	f.cursor = end
	f.markEnd = end
	return nil
}

func TestCollectAbeeTodoIndexedWindowRequiresCoverageAndPersistsNewThreads(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_new", "我明天处理")
	message.ThreadID = "omt_new"
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_new": {message}}}
	index := &abeeTodoThreadIndexFake{}
	input := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, MembershipMaxAge: 5 * time.Minute}, Baseline: start.Add(-time.Hour)}
	clock := func() time.Time { return end.Add(time.Minute) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	if evidence, err := CollectAbeeTodoIndexedWindowEvidence(context.Background(), reader, membership, index, input, clock); !errors.Is(err, ErrAbeeThreadCoverageUnknown) || len(evidence.Sources) != 0 || reader.chatReads != 0 {
		t.Fatalf("unknown history was treated as empty: evidence=%+v err=%v", evidence, err)
	}
	index.ready = true
	evidence, err := CollectAbeeTodoIndexedWindowEvidence(context.Background(), reader, membership, index, input, clock)
	if err != nil || len(evidence.Sources) != 1 || len(index.remembered) != 1 || index.remembered[0] != "omt_new" || !index.marked {
		t.Fatalf("indexed window evidence=%+v index=%+v err=%v", evidence, index, err)
	}
}

func TestCollectAbeeTodoIndexedWindowAcceptsFirstWindowAtJoinBaseline(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
	end := start.Add(5 * time.Minute)
	message := todoEvidenceMessage("om_first", "请整理登录问题")
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}}
	index := &abeeTodoThreadIndexFake{}
	input := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev",
		Group:       AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3},
		WindowStart: start, WindowEnd: end, MembershipMaxAge: 5 * time.Minute}, Baseline: start}
	evidence, err := CollectAbeeTodoIndexedWindowEvidence(context.Background(), reader,
		abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}},
		index, input, func() time.Time { return end.Add(time.Second) })
	if err != nil || len(evidence.Sources) != 1 || !index.marked || !index.markEnd.Equal(end) {
		t.Fatalf("first window evidence=%+v index=%+v err=%v", evidence, index, err)
	}
}

func TestBackfillAbeeTodoThreadsResumesAndRejectsPartialRead(t *testing.T) {
	start, _ := todoEvidenceWindow()
	baseline := start.Add(-48 * time.Hour)
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatWindowItems: func(begin, _ time.Time) []larkopenapi.ChatMessage {
		message := todoEvidenceMessage("om_old", "旧话题")
		message.CreateTime = millis(begin.Add(time.Minute).UnixMilli())
		message.ThreadID = "omt_old"
		return []larkopenapi.ChatMessage{message}
	}}
	index := &abeeTodoThreadIndexFake{}
	input := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, MembershipMaxAge: 5 * time.Minute}, Baseline: baseline}
	clock := func() time.Time { return start.Add(time.Minute) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	complete, err := BackfillAbeeTodoThreads(context.Background(), reader, membership, index, input, 1, clock)
	if complete || !errors.Is(err, ErrAbeeBackfillBudgetExceeded) || !index.cursor.Equal(baseline.Add(24*time.Hour)) || len(index.remembered) != 1 {
		t.Fatalf("first backfill complete=%v cursor=%s index=%+v err=%v", complete, index.cursor, index, err)
	}
	complete, err = BackfillAbeeTodoThreads(context.Background(), reader, membership, index, input, 1, clock)
	if err != nil || !complete || !index.cursor.Equal(start) {
		t.Fatalf("resumed backfill complete=%v cursor=%s err=%v", complete, index.cursor, err)
	}
	reader.chatWindowItems = nil
	reader.threadError = errors.New("irrelevant")
	reader.chatItems = []larkopenapi.ChatMessage{{MessageID: "om_wrong", ChatID: "oc_other", CreateTime: millis(start.Add(time.Minute).UnixMilli())}}
	index.cursor = baseline
	index.marked = false
	if complete, err := BackfillAbeeTodoThreads(context.Background(), reader, membership, index, input, 1, clock); err == nil || complete || index.marked {
		t.Fatalf("invalid backfill advanced coverage: complete=%v index=%+v err=%v", complete, index, err)
	}
}

func TestCollectAbeeTodoWindowKeepsReferencedAppCardAsContext(t *testing.T) {
	start, end := todoEvidenceWindow()
	root := todoEvidenceMessage("om_card", "旧摘要")
	root.CreateTime = millis(start.Add(-time.Hour).UnixMilli())
	root.MsgType = "interactive"
	root.Sender.SenderType = "app"
	root.Sender.ID = "cli_abee"
	root.Body.Content = `{"title":"讨论总结","elements":[[{"tag":"a","href":"https://example.com/item","text":"原消息"}]]}`
	reply := todoEvidenceMessage("om_reply", "这个链接明天我来核对")
	reply.RootID = root.MessageID
	reply.ParentID = root.MessageID
	reader := &abeeTodoContextLookupFake{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{reply}}, roots: []larkopenapi.ChatMessage{root}}
	input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || len(evidence.Sources) != 1 || len(evidence.ContextSources) != 1 {
		t.Fatalf("referenced card lost: %+v %v", evidence, err)
	}
	if evidence.Sources[0].Handle != "om_reply" || evidence.ContextSources[0].Handle != "om_card" || evidence.ContextSources[0].SenderOpenID != "" {
		t.Fatalf("app card became user evidence: %+v", evidence)
	}
	if _, ok := evidence.parts["om_card"]; ok {
		t.Fatal("background card became candidate source")
	}
	if evidence.ContextSources[0].SenderType != "app" || evidence.ContextSources[0].SenderID != "cli_abee" {
		t.Fatal("background lost app identity")
	}
	// A card posted in the same window is still background when a human
	// replies to it; it must not be promoted into the coverage contract.
	reader.roots[0].CreateTime = millis(start.Add(30 * time.Minute).UnixMilli())
	if got, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, input, func() time.Time { return end.Add(time.Minute) }); err != nil || len(got.ContextSources) != 1 || len(got.Sources) != 1 {
		t.Fatalf("same-window card was not context-only: %+v %v", got, err)
	}
	reader.roots[0].ChatID = "oc_other"
	if _, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, input, func() time.Time { return end.Add(time.Minute) }); err == nil {
		t.Fatal("foreign root accepted")
	}
	reader.roots = nil
	if _, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, input, func() time.Time { return end.Add(time.Minute) }); err == nil {
		t.Fatal("missing root accepted")
	}
}

type abeeTodoContextLookupFake struct {
	*abeeDailyHistoryFake
	roots []larkopenapi.ChatMessage
}

func (f *abeeTodoContextLookupFake) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	for _, m := range f.roots {
		if m.MessageID == id {
			return []larkopenapi.ChatMessage{m}, nil
		}
	}
	return nil, nil
}

func TestCollectAbeeTodoWindowIgnoresNonUserChangesBeforeSourceValidation(t *testing.T) {
	start, end := todoEvidenceWindow()
	for _, actor := range []string{"app", "bot"} {
		for _, deleted := range []bool{false, true} {
			t.Run(actor+map[bool]string{false: "_edit", true: "_recall"}[deleted], func(t *testing.T) {
				card := todoEvidenceMessage("om_bot_card", "机器人日报")
				card.Sender.SenderType = actor
				card.CreateTime = millis(start.Add(time.Second).UnixMilli())
				card.UpdateTime = millis(end.Add(time.Minute).UnixMilli())
				card.Deleted = deleted
				card.ThreadID = "omt_bot_root"
				message := todoEvidenceMessage("om_human", "我负责核对本轮验收记录，明天提交")
				message.ThreadID = card.ThreadID
				reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{card}, threadItems: map[string][]larkopenapi.ChatMessage{card.ThreadID: {card, message}}}
				input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute}
				membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
				evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, input, func() time.Time { return end.Add(2 * time.Minute) })
				if err != nil || len(evidence.Sources) != 1 || evidence.Sources[0].Handle != "om_human" {
					t.Fatalf("unrelated bot change blocked human source: evidence=%+v err=%v", evidence, err)
				}
				if _, err := CollectAbeeDailyMessages(context.Background(), reader, "oc_group", start, end, nil); err == nil {
					t.Fatal("shared daily historical-content guard was weakened")
				}
			})
		}
	}
}

type recalledTodoSourceFake struct {
	confirmed bool
	err       error
	calls     [][4]string
}

func (f *recalledTodoSourceFake) IsSourceRecalled(_ context.Context, env, app, chat, message string) (bool, error) {
	f.calls = append(f.calls, [4]string{env, app, chat, message})
	return f.confirmed, f.err
}
func TestCollectAbeeTodoWindowSkipsOnlyDurablyConfirmedRecalledHumanSource(t *testing.T) {
	start, end := todoEvidenceWindow()
	for _, scenario := range []string{"confirmed", "unconfirmed", "read_error", "edited_not_deleted"} {
		t.Run(scenario, func(t *testing.T) {
			recalled := todoEvidenceMessage("om_recalled", "旧承诺")
			recalled.Deleted = true
			recalled.UpdateTime = millis(end.Add(time.Minute).UnixMilli())
			if scenario == "edited_not_deleted" {
				recalled.Deleted = false
			}
			live := todoEvidenceMessage("om_live", "我负责核对记录，明天提交")
			reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{recalled, live}}
			tombstone := &recalledTodoSourceFake{confirmed: scenario != "unconfirmed"}
			if scenario == "read_error" {
				tombstone.err = errors.New("database unavailable")
			}
			input := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, RecalledSources: tombstone}
			evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, input, func() time.Time { return end.Add(2 * time.Minute) })
			if scenario == "confirmed" {
				if err != nil || len(evidence.Sources) != 1 || evidence.Sources[0].Handle != "om_live" {
					t.Fatalf("confirmed recall prevented safe replay: %+v %v", evidence, err)
				}
			} else if err == nil || len(evidence.Sources) != 0 {
				t.Fatalf("unconfirmed or edited source bypassed frozen-content guard: %+v %v", evidence, err)
			}
			if scenario != "edited_not_deleted" && (len(tombstone.calls) != 1 || tombstone.calls[0] != [4]string{"test", "abee-dev", "oc_group", "om_recalled"}) {
				t.Fatalf("recall lookup crossed scope: %+v", tombstone.calls)
			}
		})
	}
}

// Chat history does not list replies to roots created before the window.
type todoCoordinateIndexFake struct {
	*abeeTodoThreadIndexFake
	ids []string
	err error
}

func (f *todoCoordinateIndexFake) WindowMessageIDs(context.Context, string, string, string, time.Time, time.Time) ([]string, error) {
	return f.ids, f.err
}
func TestTodoIndexedCollectionFindsFirstReplyToOldRoot(t *testing.T) {
	start, end := todoEvidenceWindow()
	root := todoEvidenceMessage("om_root", "兼容说明暂等负责人")
	root.CreateTime = millis(start.Add(-2 * time.Hour).UnixMilli())
	root.ThreadID = "omt_late"
	reply := todoEvidenceMessage("om_reply", "兼容说明由我负责，今天18点交付")
	reply.ThreadID = "omt_late"
	reply.RootID = root.MessageID
	reply.ParentID = root.MessageID
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_late": {root, reply}}}
	index := &todoCoordinateIndexFake{abeeTodoThreadIndexFake: &abeeTodoThreadIndexFake{ready: true}, ids: []string{reply.MessageID}}
	in := AbeeTodoIndexedWindowInput{Baseline: start.Add(-3 * time.Hour), Window: AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, MembershipMaxAge: 5 * time.Minute}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	got, err := CollectAbeeTodoIndexedWindowEvidence(context.Background(), reader, member, index, in, func() time.Time { return end.Add(time.Minute) })
	if err != nil || len(got.Sources) != 1 || got.Sources[0].Handle != reply.MessageID || len(got.ContextSources) != 1 {
		t.Fatalf("late first reply lost: sources=%v context=%v err=%v", got.Sources, got.ContextSources, err)
	}
	index.err = errors.New("index unavailable")
	if _, err := CollectAbeeTodoIndexedWindowEvidence(context.Background(), reader, member, index, in, func() time.Time { return end.Add(time.Minute) }); err == nil {
		t.Fatal("failed index became empty window")
	}
}
