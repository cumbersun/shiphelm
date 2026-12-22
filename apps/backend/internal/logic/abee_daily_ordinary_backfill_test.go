package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type ordinaryBackfillReader struct {
	items  []larkopenapi.ChatMessage
	err    error
	reads  int
	chatID string
}

func (r *ordinaryBackfillReader) ListChats(context.Context) ([]larkopenapi.ChatSummary, error) {
	chatID := r.chatID
	if chatID == "" {
		chatID = "oc_group"
	}
	return []larkopenapi.ChatSummary{{ChatID: chatID}}, nil
}
func (r *ordinaryBackfillReader) ListChatMessages(context.Context, string, time.Time, time.Time) ([]larkopenapi.ChatMessage, error) {
	r.reads++
	return r.items, r.err
}
func (r *ordinaryBackfillReader) ListThreadMessages(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return nil, nil
}

type ordinaryBackfillIndex struct {
	cursor time.Time
	ids    []string
	writes int
	err    error
}

func (i *ordinaryBackfillIndex) OrdinaryThreadCursor(context.Context, repo.AbeeDailySummaryJob) (time.Time, error) {
	return i.cursor, nil
}
func (i *ordinaryBackfillIndex) AdvanceOrdinaryThreadCoverage(_ context.Context, _ repo.AbeeDailySummaryJob,
	_, end time.Time, ids []string, _ time.Duration,
) error {
	i.writes++
	if i.err != nil {
		return i.err
	}
	i.cursor = end
	i.ids = append(i.ids, ids...)
	return nil
}

func TestBackfillAbeeOrdinaryThreadsOnlyMarksCompleteValidHistory(t *testing.T) {
	joined := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowEnd: joined.Add(2 * time.Hour)}
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_group", ThreadID: "omt_1", CreateTime: millis(joined.Add(time.Minute).UnixMilli())}
	for _, tc := range []struct {
		name      string
		items     []larkopenapi.ChatMessage
		readError error
		wantWrite bool
	}{
		{name: "complete", items: []larkopenapi.ChatMessage{message}, wantWrite: true},
		{name: "pagination failed", items: []larkopenapi.ChatMessage{message}, readError: errors.New("page 2 unavailable")},
		{name: "wrong chat", items: []larkopenapi.ChatMessage{{MessageID: "om_1", ChatID: "other", CreateTime: message.CreateTime}}},
		{name: "wrong time", items: []larkopenapi.ChatMessage{{MessageID: "om_1", ChatID: "oc_group", CreateTime: millis(joined.Add(-time.Minute).UnixMilli())}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reader := &ordinaryBackfillReader{items: tc.items, err: tc.readError}
			index := &ordinaryBackfillIndex{cursor: joined}
			complete, err := BackfillAbeeOrdinaryThreads(context.Background(), reader, index, job, 1, 5*time.Minute)
			if tc.wantWrite {
				if err != nil || !complete || index.writes != 1 || len(index.ids) != 1 || index.ids[0] != "omt_1" || !index.cursor.Equal(job.WindowEnd) {
					t.Fatalf("complete=%v writes=%d ids=%v cursor=%v err=%v", complete, index.writes, index.ids, index.cursor, err)
				}
			} else if err == nil || complete || index.writes != 0 || !index.cursor.Equal(joined) {
				t.Fatalf("incomplete history advanced: complete=%v writes=%d cursor=%v err=%v", complete, index.writes, index.cursor, err)
			}
		})
	}
}

func TestOrdinaryBackfillSecondPrecisionEdgesDoNotStrandFollowingWindows(t *testing.T) {
	joined := time.Now().Add(-2 * time.Hour).Truncate(time.Minute).Add(569 * time.Millisecond)
	end := joined.Truncate(time.Minute).Add(10 * time.Minute)
	job := repo.AbeeDailySummaryJob{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", GroupScope: "unbound", RunKind: "daily", MembershipGeneration: 1, MembershipJoinedAt: &joined, WindowEnd: end}
	reader := &ordinaryBackfillReader{items: []larkopenapi.ChatMessage{
		{MessageID: "om_before_join", ChatID: job.ChatID, ThreadID: "omt_forbidden", CreateTime: millis(joined.Truncate(time.Second).Add(100 * time.Millisecond).UnixMilli())},
		{MessageID: "om_current", ChatID: job.ChatID, ThreadID: "omt_current", CreateTime: millis(joined.Add(time.Minute).UnixMilli())},
		{MessageID: "om_next", ChatID: job.ChatID, ThreadID: "omt_next", CreateTime: millis(end.Add(755 * time.Millisecond).UnixMilli())},
	}}
	index := &ordinaryBackfillIndex{cursor: joined}
	complete, err := BackfillAbeeOrdinaryThreads(context.Background(), reader, index, job, 1, 5*time.Minute)
	if err != nil || !complete || index.writes != 1 || len(index.ids) != 1 || index.ids[0] != "omt_current" || !index.cursor.Equal(end) {
		t.Fatalf("rounded API edges blocked coverage or leaked evidence: complete=%t ids=%v writes=%d err=%v", complete, index.ids, index.writes, err)
	}
	reader.items = reader.items[2:]
	job.WindowEnd = end.Add(10 * time.Minute)
	complete, err = BackfillAbeeOrdinaryThreads(context.Background(), reader, index, job, 1, 5*time.Minute)
	if err != nil || !complete || len(index.ids) != 2 || index.ids[1] != "omt_next" || index.writes != 2 {
		t.Fatalf("next window lost its edge message: complete=%t ids=%v err=%v", complete, index.ids, err)
	}
}
