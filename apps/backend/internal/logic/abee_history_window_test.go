package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeHistoryWindowOnlyIgnoresSecondRoundingEnvelope(t *testing.T) {
	start := time.Date(2026, 11, 2, 11, 20, 0, 569000000, abeeDailyZone)
	end := start.Truncate(time.Second).Add(10 * time.Minute)
	for _, tc := range []struct {
		name          string
		at            time.Time
		include, fail bool
	}{
		{"before joined within start second", start.Truncate(time.Second), false, false},
		{"start inclusive", start, true, false},
		{"before end", end.Add(-time.Millisecond), true, false},
		{"end exclusive", end, false, false},
		{"real API end-second response", end.Add(755 * time.Millisecond), false, false},
		{"last millisecond of end second", end.Add(999 * time.Millisecond), false, false},
		{"too old", start.Truncate(time.Second).Add(-time.Millisecond), false, true},
		{"too new", end.Add(time.Second), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_group", CreateTime: millis(tc.at.UnixMilli())}
			include, err := abeeHistoryMessageInWindow(m, m.ChatID, start, end)
			if include != tc.include || (err != nil) != tc.fail {
				t.Fatalf("include=%t err=%v", include, err)
			}
			m.ChatID = "oc_foreign"
			if include, err := abeeHistoryMessageInWindow(m, "oc_group", start, end); include || err == nil {
				t.Fatal("rounding envelope admitted a foreign chat")
			}
		})
	}
	for _, m := range []larkopenapi.ChatMessage{
		{ChatID: "oc_group", CreateTime: millis(end.UnixMilli())},
		{MessageID: "om_bad", ChatID: "oc_group", CreateTime: "invalid"},
	} {
		if include, err := abeeHistoryMessageInWindow(m, "oc_group", start, end); include || err == nil {
			t.Fatal("invalid identity/timestamp accepted as rounding")
		}
	}
}

func TestBackfillSharedSecondBoundariesAcrossTodoAndRequirementDaily(t *testing.T) {
	end := time.Now().Add(-time.Hour).Truncate(time.Minute)
	start := end.Add(-10 * time.Minute)
	reader := func() *abeeDailyHistoryFake {
		return &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{
			{MessageID: "om_current", ChatID: "oc_group", ThreadID: "omt_current", CreateTime: millis(start.Add(time.Minute).UnixMilli())},
			{MessageID: "om_next", ChatID: "oc_group", ThreadID: "omt_next", CreateTime: millis(end.Add(755 * time.Millisecond).UnixMilli())},
		}}
	}
	t.Run("requirement daily", func(t *testing.T) {
		index := &abeeDailyThreadIndexFake{cursor: start}
		job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "app", ChatID: "oc_group", WindowStart: end}
		complete, err := BackfillAbeeDailyThreads(context.Background(), reader(), index, job, 1)
		if err != nil || !complete || !index.cursor.Equal(end) || len(index.remembered) != 1 || index.remembered[0] != "omt_current" {
			t.Fatalf("boundary blocked daily coverage or leaked next window: complete=%t ids=%v err=%v", complete, index.remembered, err)
		}
	})
	t.Run("todo", func(t *testing.T) {
		index := &abeeTodoThreadIndexFake{cursor: start}
		input := AbeeTodoIndexedWindowInput{Window: AbeeTodoWindowCollectionInput{Environment: "test", AppID: "app", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: end, MembershipMaxAge: 5 * time.Minute}, Baseline: start}
		member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
		complete, err := BackfillAbeeTodoThreads(context.Background(), reader(), member, index, input, 1, func() time.Time { return end.Add(time.Minute) })
		if err != nil || !complete || !index.cursor.Equal(end) || len(index.remembered) != 1 || index.remembered[0] != "omt_current" {
			t.Fatalf("boundary blocked TODO coverage or leaked next window: complete=%t ids=%v err=%v", complete, index.remembered, err)
		}
	})
}
