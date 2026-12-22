package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestRunAbeeTodoFormalGroupProcessesFirstCompleteWindow(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
	batch, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	end, _ := batch.cutoffAfter(start, false)
	message := todoEvidenceMessage("om_first", "只是讨论一下")
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start}}
	progress := &abeeTodoProgressFake{cursor: start}
	index := &abeeTodoThreadIndexFake{}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	result, processed, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member,
		abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{},
		&abeeTodoSubmitStoreFake{},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"none"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"checked"}],"verdicts":[]}`},
		input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || !processed || result.Disposition != "no_todo" || !progress.advanced || !index.marked || reader.chatReads != 1 {
		t.Fatalf("first group window result=%+v processed=%v progress=%+v index=%+v reads=%d err=%v",
			result, processed, progress, index, reader.chatReads, err)
	}
	progress.advanced = false
	reader.chatReads = 0
	result, processed, err = RunAbeeTodoFormalGroup(context.Background(), "oc_group", member,
		abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{},
		&abeeTodoSubmitStoreFake{}, nil, nil, input, func() time.Time { return end.Add(-time.Second) })
	if err != nil || processed || progress.advanced || reader.chatReads != 0 || result.Disposition != "" {
		t.Fatalf("open window was read: processed=%v reads=%d err=%v", processed, reader.chatReads, err)
	}
}

func TestRunAbeeTodoFormalGroupReportsDeferredWindowWithoutAdvancing(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
	batch, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	end, _ := batch.cutoffAfter(start, false)
	message := todoEvidenceMessage("om_first", "这个请明天做")
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start}}
	progress := &abeeTodoProgressFake{cursor: start}
	result, processed, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member,
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, progress,
		&abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"defer"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"checked"}],"verdicts":[]}`},
		AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
			ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute},
		func() time.Time { return end.Add(time.Minute) })
	if !errors.Is(err, ErrAbeeTodoWindowDeferred) || processed || progress.advanced || result.Disposition != "deferred" {
		t.Fatalf("deferred window result=%+v processed=%v progress=%+v err=%v", result, processed, progress, err)
	}
}

func TestRunAbeeTodoFormalGroupRejectsLeftMembershipBeforeHistory(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", MembershipMaxAge: 5 * time.Minute}
	_, processed, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group",
		abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupLeft, Generation: 3, JoinedAt: start}},
		abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, &abeeTodoProgressFake{cursor: start},
		&abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, nil, nil, input, func() time.Time { return start.Add(10 * time.Minute) })
	if err == nil || processed || reader.chatReads != 0 {
		t.Fatalf("left group reached history: processed=%v reads=%d err=%v", processed, reader.chatReads, err)
	}
}

func TestAbeeTodoFormalConfiguredTwoBatchesDoNotReadBetweenCutoffs(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute).In(abeeDailyZone)
	schedule, err := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{
		TodoBatchCollectAt: []string{start.Add(20 * time.Minute).Format("15:04"), start.Add(40 * time.Minute).Format("15:04")},
		TodoBatchSendAt:    []string{start.Add(30 * time.Minute).Format("15:04"), start.Add(50 * time.Minute).Format("15:04")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, chat := range []string{"oc_first", "oc_second"} {
		message := todoEvidenceMessage("om_first", "只是讨论一下")
		message.ChatID = chat
		reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: chat}}, chatItems: []larkopenapi.ChatMessage{message}}, contents: []larkopenapi.ChatMessage{message}}
		member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start}}
		progress := &abeeTodoProgressFake{cursor: start}
		input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, BatchSchedule: &schedule}
		for batch := 1; batch <= 2; batch++ {
			end := start.Add(time.Duration(batch*20) * time.Minute)
			message.CreateTime = millis(progress.cursor.Add(time.Minute).UnixMilli())
			message.UpdateTime = message.CreateTime
			reader.chatItems = []larkopenapi.ChatMessage{message}
			reader.contents = []larkopenapi.ChatMessage{message}
			reader.chatReads = 0
			run := func(now time.Time, extract, review abeeTodoAgentAsker) (bool, error) {
				_, done, e := RunAbeeTodoFormalGroup(context.Background(), chat, member, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, progress, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, input, func() time.Time { return now })
				return done, e
			}
			if done, e := run(end.Add(-time.Second), nil, nil); e != nil || done || reader.chatReads != 0 {
				t.Fatalf("open window read/model: %v %v %d", done, e, reader.chatReads)
			}
			extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"none"}],"candidates":[]}`}
			review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"checked"}],"verdicts":[]}`}
			if done, e := run(end.Add(time.Minute), extract, review); e != nil || !done || !progress.advanced || reader.chatReads != 1 {
				t.Fatalf("closed batch=%d done=%v reads=%d err=%v", batch, done, reader.chatReads, e)
			}
			progress.cursor = end
			progress.advanced = false
			reader.chatReads = 0
			if done, e := run(end.Add(2*time.Minute), nil, nil); e != nil || done || reader.chatReads != 0 {
				t.Fatalf("restart repeated closed batch: %v %v", done, e)
			}
		}
	}
}

type abeeFormalGapIndex struct {
	abeeTodoThreadIndexFake
	from time.Time
}

func (i *abeeFormalGapIndex) CoverageBaseline(_ context.Context, _, _, _ string, _ int, requested time.Time) (time.Time, error) {
	if i.from.Before(requested) {
		return i.from, nil
	}
	return requested, nil
}
func (i *abeeFormalGapIndex) CoverageReady(_ context.Context, _, _, _ string, _ int, baseline, through time.Time) (bool, error) {
	return !i.from.After(baseline) && !i.cursor.Before(through), nil
}
func (i *abeeFormalGapIndex) MarkCovered(_ context.Context, _, _, _ string, _ int, start, end time.Time) error {
	if start.After(i.cursor) {
		return errors.New("coverage gap")
	}
	i.cursor = end
	i.marked = true
	return nil
}
func TestAbeeFormalResumesOldCoverageWithoutExtractingHistoricalMessages(t *testing.T) {
	start := time.Date(2026, 11, 6, 18, 0, 0, 0, abeeDailyZone)
	schedule, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{TodoBatchCollectAt: []string{"19:00", "19:15"}, TodoBatchSendAt: []string{"19:10", "19:16"}})
	message := todoEvidenceMessage("om_first", "只是讨论一下")
	message.CreateTime = millis(start.Add(time.Minute).UnixMilli())
	message.UpdateTime = message.CreateTime
	old := todoEvidenceMessage("om_old", "旧消息不能当新任务")
	old.CreateTime = millis(start.Add(-time.Hour).UnixMilli())
	old.UpdateTime = old.CreateTime
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatWindowItems: func(a, b time.Time) []larkopenapi.ChatMessage {
		if b.Equal(start) {
			return []larkopenapi.ChatMessage{old}
		}
		return []larkopenapi.ChatMessage{message}
	}}, contents: []larkopenapi.ChatMessage{message}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-24 * time.Hour)}}
	index := &abeeFormalGapIndex{abeeTodoThreadIndexFake: abeeTodoThreadIndexFake{cursor: start.Add(-7 * time.Hour)}, from: start.Add(-24 * time.Hour)}
	progress := &abeeTodoProgressFake{cursor: start}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, BatchSchedule: &schedule, BatchTestStart: start}
	extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"none"}],"candidates":[]}`}
	review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_first","status":"checked"}],"verdicts":[]}`}
	// Do not backfill during the open collection window.
	_, _, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member, abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, input, func() time.Time { return start.Add(59 * time.Minute) })
	if err != nil || reader.chatReads != 0 {
		t.Fatalf("open window read history: %v reads=%d", err, reader.chatReads)
	}
	result, done, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member, abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, input, func() time.Time { return start.Add(61 * time.Minute) })
	if err != nil || !done || result.Disposition != "no_todo" || !progress.advanced || reader.chatReads != 2 || strings.Contains(extract.prompt, "om_old") || strings.Contains(review.prompt, "om_old") {
		t.Fatalf("result=%+v done=%v reads=%d err=%v", result, done, reader.chatReads, err)
	}
}

func TestAbeeFormalCoverageBackfillBudgetDoesNotAdvanceTaskWindow(t *testing.T) {
	start := time.Date(2026, 11, 6, 18, 0, 0, 0, abeeDailyZone)
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-72 * time.Hour)}}
	index := &abeeFormalGapIndex{abeeTodoThreadIndexFake: abeeTodoThreadIndexFake{cursor: start.Add(-49 * time.Hour)}, from: start.Add(-72 * time.Hour)}
	progress := &abeeTodoProgressFake{cursor: start}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", MembershipMaxAge: 5 * time.Minute, BatchTestStart: start}
	for _, hours := range []int{25, 1} {
		_, done, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member, abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, nil, nil, input, func() time.Time { return start.Add(24 * time.Hour) })
		if !errors.Is(err, ErrAbeeBackfillBudgetExceeded) || done || progress.advanced || !index.cursor.Equal(start.Add(-time.Duration(hours)*time.Hour)) {
			t.Fatalf("budget done=%v progress=%+v cursor=%s err=%v", done, progress, index.cursor, err)
		}
	}
	if reader.chatReads != 2 {
		t.Fatalf("unbounded reads=%d", reader.chatReads)
	}
}

type abeeFormalHistoryFailure struct{ *abeeTodoForwardReader }

func (r abeeFormalHistoryFailure) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	return nil, errors.New("history unavailable")
}
func TestAbeeFormalCoverageReadFailurePreservesBothCursors(t *testing.T) {
	start := time.Date(2026, 11, 6, 18, 0, 0, 0, abeeDailyZone)
	index := &abeeFormalGapIndex{abeeTodoThreadIndexFake: abeeTodoThreadIndexFake{cursor: start.Add(-7 * time.Hour)}, from: start.Add(-24 * time.Hour)}
	progress := &abeeTodoProgressFake{cursor: start}
	reader := abeeFormalHistoryFailure{&abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-24 * time.Hour)}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", MembershipMaxAge: 5 * time.Minute, BatchTestStart: start}
	_, done, err := RunAbeeTodoFormalGroup(context.Background(), "oc_group", member, abeeTodoBindingFake{scope: "unbound"}, reader, index, progress, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, nil, nil, input, func() time.Time { return start.Add(24 * time.Hour) })
	if err == nil || !strings.Contains(err.Error(), "history unavailable") || done || progress.advanced || index.marked || !index.cursor.Equal(start.Add(-7*time.Hour)) {
		t.Fatalf("failed read advanced: done=%v progress=%+v index=%+v err=%v", done, progress, index, err)
	}
}
