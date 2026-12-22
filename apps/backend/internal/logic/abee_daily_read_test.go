package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeDailyReadFailureReasonIsSafeAndSpecific(t *testing.T) {
	if got := AbeeDailyReadFailureReason(dailyReadForbidden("message_context_missing")); got != "message_context_missing" {
		t.Fatalf("failure reason=%q", got)
	}
	if got := AbeeDailyReadFailureReason(errors.New("unrelated")); got != "" {
		t.Fatalf("unrelated error reason=%q", got)
	}
}

type dailyReadMessageLookup struct{ message larkabee.LarkMessage }

func (f dailyReadMessageLookup) GetMessage(context.Context, string) (larkabee.LarkMessage, error) {
	return f.message, nil
}

type dailyReadResolver struct{ userID string }

func (f dailyReadResolver) Resolve(context.Context, string) (larkabee.UserIdentity, error) {
	return larkabee.UserIdentity{UserID: f.userID}, nil
}

type dailyReadStore struct {
	chatID   string
	rows     []repo.AbeeDailyPublishedCard
	outcomes []repo.AbeeDailyProcessingOutcome
}

func (f *dailyReadStore) PublishedCards(_ context.Context, _, _, chatID, _, _ string, _ *repo.AbeeDailyTimeRange) ([]repo.AbeeDailyPublishedCard, error) {
	f.chatID = chatID
	return f.rows, nil
}

func (f *dailyReadStore) ProcessingOutcomes(_ context.Context, _, _, chatID, _, _ string, before time.Time, _ *repo.AbeeDailyTimeRange) ([]repo.AbeeDailyProcessingOutcome, error) {
	f.chatID = chatID
	var rows []repo.AbeeDailyProcessingOutcome
	for _, row := range f.outcomes {
		if !row.WindowEnd.After(before) {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func TestReadDailySummariesIncludesQuietReasonsOnlyForCurrentGroup(t *testing.T) {
	now := time.Date(2026, 10, 11, 10, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	start := now.Add(-10 * time.Minute)
	store := &dailyReadStore{outcomes: []repo.AbeeDailyProcessingOutcome{{LocalDate: "2026-10-11", RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Status: "NO_CHANGE", Reason: repo.AbeeDailyAgentSkipped, Count: 1}}}
	lookup := dailyReadMessageLookup{message: larkabee.LarkMessage{ChatID: "oc_current", SenderID: "ou_sender", SenderType: "user", CreatedAt: now.Add(-time.Minute)}}
	rows, err := readDailySummariesForMessage(context.Background(), "owner", "om_question", "2026-10-11", "2026-10-11", "test", "cli_app", now, lookup, dailyReadResolver{userID: "owner"}, store, nil)
	if err != nil || len(rows) != 1 || rows[0].RecordType != "processing" || rows[0].Status != "NO_CHANGE" || rows[0].Reason != repo.AbeeDailyAgentSkipped || rows[0].Text != "" || rows[0].MessageID != "" || store.chatID != "oc_current" {
		t.Fatalf("rows=%+v group=%q err=%v", rows, store.chatID, err)
	}
}

func TestReadDailySummariesRequiresCurrentAuthorsMessage(t *testing.T) {
	now := time.Date(2026, 10, 9, 1, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	card := `{"header":{"title":{"content":"昨日讨论总结"}},"elements":[{"tag":"div","text":{"content":"[BUG-2587](https://example.test/bug) 待复测"}}]}`
	start := time.Date(2026, 10, 8, 9, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	store := &dailyReadStore{rows: []repo.AbeeDailyPublishedCard{{LocalDate: "2026-10-08", RunKind: "debug", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Content: card, MessageID: "om_card"}}}
	lookup := dailyReadMessageLookup{message: larkabee.LarkMessage{ChatID: "oc_current", SenderID: "ou_sender", SenderType: "user", CreatedAt: now.Add(-time.Minute)}}
	rows, err := readDailySummariesForMessage(context.Background(), "owner", "om_question", "2026-10-08", "2026-10-08", "test", "cli_app", now, lookup, dailyReadResolver{userID: "owner"}, store, nil)
	if err != nil || len(rows) != 1 || store.chatID != "oc_current" || rows[0].RunKind != "debug" || rows[0].WindowStart != "2026-10-08T09:00:00+08:00" || rows[0].WindowEnd != "2026-10-08T09:05:00+08:00" || rows[0].Text != "昨日讨论总结\n[BUG-2587](https://example.test/bug) 待复测" {
		t.Fatalf("rows=%+v chat=%q err=%v", rows, store.chatID, err)
	}
	store.chatID = ""
	_, err = readDailySummariesForMessage(context.Background(), "other", "om_question", "2026-10-08", "2026-10-08", "test", "cli_app", now, lookup, dailyReadResolver{userID: "owner"}, store, nil)
	if !errors.Is(err, ErrAbeeDailyReadForbidden) || AbeeDailyReadFailureReason(err) != "user_identity_mismatch" || store.chatID != "" {
		t.Fatalf("different user read group: %v %s", err, store.chatID)
	}
	old := dailyReadMessageLookup{message: larkabee.LarkMessage{ChatID: "oc_current", SenderID: "ou_sender", SenderType: "user", CreatedAt: now.Add(-time.Hour)}}
	_, err = readDailySummariesForMessage(context.Background(), "owner", "om_question", "2026-10-08", "2026-10-08", "test", "cli_app", now, old, dailyReadResolver{userID: "owner"}, store, nil)
	if !errors.Is(err, ErrAbeeDailyReadForbidden) || AbeeDailyReadFailureReason(err) != "lark_message_time_invalid" || store.chatID != "" {
		t.Fatalf("stale message read group: %v %s", err, store.chatID)
	}
}

func TestReadDailySummariesReportsMissingContextPrecisely(t *testing.T) {
	now := time.Date(2026, 10, 9, 1, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	lookup := dailyReadMessageLookup{message: larkabee.LarkMessage{ChatID: "oc_current", SenderID: "ou_sender", SenderType: "user", CreatedAt: now.Add(-time.Minute)}}
	resolver := dailyReadResolver{userID: "owner"}
	store := &dailyReadStore{}

	for _, tc := range []struct {
		name, userID, messageID, wantReason string
	}{
		{name: "user context", messageID: "om_question", wantReason: "user_context_missing"},
		{name: "message ID", userID: "owner", wantReason: "message_id_missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readDailySummariesForMessage(context.Background(), tc.userID, tc.messageID, "2026-10-08", "2026-10-08", "test", "cli_app", now, lookup, resolver, store, nil)
			if !errors.Is(err, ErrAbeeDailyReadForbidden) || AbeeDailyReadFailureReason(err) != tc.wantReason {
				t.Fatalf("error=%v reason=%q, want %q", err, AbeeDailyReadFailureReason(err), tc.wantReason)
			}
		})
	}
}
