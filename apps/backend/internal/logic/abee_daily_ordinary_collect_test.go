package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryCollectionIndexFake struct {
	abeeDailyThreadIndexFake
	qualified bool
	checks    int
	known     []string
	newIDs    []string
	newStart  time.Time
}

func (f *ordinaryCollectionIndexFake) OrdinaryDailyJobQualified(context.Context, repo.AbeeDailySummaryJob, time.Duration) (bool, error) {
	f.checks++
	return f.qualified, nil
}
func (f *ordinaryCollectionIndexFake) OrdinaryKnownThreadIDs(context.Context, repo.AbeeDailySummaryJob) ([]string, error) {
	return f.known, nil
}
func (f *ordinaryCollectionIndexFake) AdvanceOrdinaryThreadCoverage(_ context.Context, _ repo.AbeeDailySummaryJob,
	start, _ time.Time, ids []string, _ time.Duration,
) error {
	f.newStart = start
	f.newIDs = append(f.newIDs, ids...)
	return nil
}

func TestCollectAbeeOrdinaryDailyJobMessagesUsesJoinGenerationAndOldTopicReplies(t *testing.T) {
	joined := time.Date(2026, 10, 19, 9, 0, 0, 0, abeeDailyZone)
	end := joined.Add(8 * time.Hour)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", GroupScope: "unbound", RunKind: "daily",
		MembershipGeneration: 2, MembershipJoinedAt: &joined, WindowStart: joined.Add(-9 * time.Hour), WindowEnd: end}
	root := larkopenapi.ChatMessage{MessageID: "om_root", ChatID: "oc_group", ThreadID: "omt_old", CreateTime: millis(joined.Add(-24 * time.Hour).UnixMilli())}
	reply := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: "oc_group", ThreadID: "omt_old", RootID: "om_root", CreateTime: millis(joined.Add(time.Hour).UnixMilli())}
	reader := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_old": {root, reply}}}
	index := &ordinaryCollectionIndexFake{qualified: true, known: []string{"omt_old"}}
	got, err := CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, index, job, 5*time.Minute)
	if err != nil || len(got.Messages) != 1 || got.Messages[0].MessageID != "om_reply" || len(got.ContextMessages) != 1 || got.ContextMessages[0].MessageID != "om_root" || index.checks != 2 {
		t.Fatalf("ordinary collection=%+v checks=%d err=%v", got, index.checks, err)
	}
	index.qualified = false
	reader.chatReads = 0
	if got, err := CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, index, job, 5*time.Minute); err == nil || len(got.Messages) != 0 || reader.chatReads != 0 {
		t.Fatalf("unqualified job read messages: %+v err=%v reads=%d", got, err, reader.chatReads)
	}
	index.qualified = true
	reader.threadError = errors.New("page 2 failed")
	if got, err := CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, index, job, 5*time.Minute); err == nil || len(got.Messages) != 0 {
		t.Fatalf("partial thread history accepted: %+v err=%v", got, err)
	}
}

func TestCollectAbeeOrdinaryDailyJobMessagesRemembersEventDiscoveredTopic(t *testing.T) {
	joined := time.Date(2026, 10, 12, 9, 0, 0, 0, abeeDailyZone)
	windowStart := joined.AddDate(0, 0, 7)
	reply := larkopenapi.ChatMessage{MessageID: "om_reply", ChatID: "oc_group", ThreadID: "omt_new", CreateTime: millis(windowStart.Add(time.Minute).UnixMilli())}
	reader := &dailyDetailHistoryFake{abeeDailyHistoryFake: abeeDailyHistoryFake{
		chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_new": {reply}},
	}, details: map[string][]larkopenapi.ChatMessage{"om_reply": {reply}}}
	index := &ordinaryCollectionIndexFake{qualified: true}
	index.windowIDs = []string{"om_reply"}
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", GroupScope: "unbound", RunKind: "daily",
		MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowStart: windowStart, WindowEnd: windowStart.Add(2 * time.Hour)}
	got, err := CollectAbeeOrdinaryDailyJobMessages(context.Background(), reader, index, job, 5*time.Minute)
	if err != nil || len(got.Messages) != 1 || len(index.newIDs) != 1 || index.newIDs[0] != "omt_new" || !index.newStart.Equal(windowStart) || index.checks != 2 {
		t.Fatalf("event topic result=%+v newIDs=%v start=%v checks=%d err=%v", got, index.newIDs, index.newStart, index.checks, err)
	}
}
