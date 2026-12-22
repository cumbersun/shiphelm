package repo

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyCardRepairIntegrationTouchesOnlyWithheldCards(t *testing.T) {
	db, r, job, draft := dailyTwoPhaseFixture(t)
	ctx := context.Background()
	draft.Version, draft.PreviousStateSnapshot, draft.BodySourcesComplete = 2, json.RawMessage(`[]`), true
	draft.BodySources = []AbeeDailyBodySource{{MessageID: "om_body", ChatID: job.ChatID, Version: strings.Repeat("a", 64)}}
	c := dailyTwoPhaseClaim(t, r, job, draft)
	c.BodySourceCheck = &AbeeDailyBodySourceCheck{Outcome: "unverified", Expected: 1, CheckedAt: time.Now().UTC()}
	notice := `{"elements":[{"text":{"content":"发送前未能完整核实原讨论消息，本次不展示提前生成的讨论正文。"}}]}`
	if _, err := r.FreezeDraft(ctx, *c, notice, []byte(`[]`), time.Now().UTC(), ""); err != nil {
		t.Fatal(err)
	}
	store := NewAbeeDailyCardRepairRepository(db, job.Environment, job.AppID)
	list := func(date time.Time, chats ...string) []AbeeDailyWithheldCard {
		t.Helper()
		cards, err := store.ListWithheldCards(ctx, date, chats, 10)
		if err != nil {
			t.Fatal(err)
		}
		return cards
	}
	if len(list(job.LocalDate)) != 0 {
		t.Fatal("an unconfirmed send must not be repaired")
	}
	if err := r.MarkSent(ctx, job.ID, "om_notice"); err != nil {
		t.Fatal(err)
	}
	if len(list(job.LocalDate.AddDate(0, 0, 1))) != 0 || len(list(job.LocalDate, "oc_other")) != 0 {
		t.Fatal("repair crossed its date or chat scope")
	}
	cards := list(job.LocalDate, job.ChatID)
	if len(cards) != 1 || cards[0].MessageID != "om_notice" || cards[0].Content != notice {
		t.Fatalf("cards=%+v", cards)
	}
	if err := store.RecordRepairedCard(ctx, cards[0], `{"elements":[{"text":{"content":"总结"}}]}`, "om_new"); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordRepairedCard(ctx, cards[0], `{"elements":[]}`, "om_again"); err == nil {
		t.Fatal("a stale repair overwrote a newer card")
	}
	var row struct{ Content, MessageID, State string }
	if err := db.Raw(`SELECT i.content, i.message_id, j.state_snapshot::text AS state FROM lark_abee_daily_summary_jobs j JOIN lark_abee_daily_summary_send_intents i ON i.job_id=j.id WHERE j.id=?::uuid`, job.ID).Scan(&row).Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(row.Content, "总结") || row.MessageID != "om_new" || !strings.Contains(row.State, "drafted") || len(list(job.LocalDate)) != 0 {
		t.Fatalf("row=%+v", row)
	}
}
