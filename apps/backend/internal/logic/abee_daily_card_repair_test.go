package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
)

type dailyRepairStoreFake struct {
	cards    []repo.AbeeDailyWithheldCard
	recorded map[string]string
	content  string
}

func (f *dailyRepairStoreFake) ListWithheldCards(context.Context, time.Time, []string, int) ([]repo.AbeeDailyWithheldCard, error) {
	return f.cards, nil
}
func (f *dailyRepairStoreFake) RecordRepairedCard(_ context.Context, card repo.AbeeDailyWithheldCard, content, messageID string) error {
	f.recorded[card.Job.ID], f.content = messageID, content
	return nil
}

type dailyRepairMessengerFake struct {
	*dailyPerMessageReader
	calls              []string
	updateErr, sendErr error
	recallErr          error
	content, intent    string
}

func (f *dailyRepairMessengerFake) UpdateCard(_ context.Context, id, content string) error {
	f.calls, f.content = append(f.calls, "update "+id), content
	return f.updateErr
}
func (f *dailyRepairMessengerFake) RecallMessage(_ context.Context, id string) error {
	f.calls = append(f.calls, "recall "+id)
	return f.recallErr
}
func (f *dailyRepairMessengerFake) SendMessageWithUUID(_ context.Context, chat, _, _, content, intent string) (string, error) {
	f.calls, f.content, f.intent = append(f.calls, "send "+chat), content, intent
	return "om_new", f.sendErr
}

func dailyRepairFixture(t *testing.T) (*abeeDailySummaryProcessor, *dailyRepairStoreFake, *dailyRepairMessengerFake) {
	t.Helper()
	p, reader, delivery, _ := dailySourceNoteFixture(t)
	card := repo.AbeeDailyWithheldCard{Job: delivery.claim.Job, Draft: delivery.claim.Draft, MessageID: "om_notice", Content: "notice"}
	return p, &dailyRepairStoreFake{cards: []repo.AbeeDailyWithheldCard{card}, recorded: map[string]string{}}, &dailyRepairMessengerFake{dailyPerMessageReader: reader}
}

func TestDailyCardRepairRestoresTheStoredSummary(t *testing.T) {
	for _, c := range []struct{ mode, calls, message string }{
		{dailyCardRepairUpdate, "update om_notice", "om_notice"},
		{dailyCardRepairReplace, "send oc_group,recall om_notice", "om_new"},
	} {
		t.Run(c.mode, func(t *testing.T) {
			p, store, messenger := dailyRepairFixture(t)
			c.calls = strings.Replace(c.calls, "oc_group", store.cards[0].Job.ChatID, 1)
			r, err := p.repairDailyCards(context.Background(), store, messenger, time.Now(), c.mode, nil, time.Millisecond)
			if err != nil || r.Repaired != 1 || strings.Join(messenger.calls, ",") != c.calls || store.recorded["note"] != c.message {
				t.Fatalf("result=%+v err=%v calls=%v recorded=%v", r, err, messenger.calls, store.recorded)
			}
			if !strings.Contains(store.content, "周五提测") || !strings.Contains(store.content, "周一评审") || strings.Contains(store.content, "未能") || store.content != messenger.content {
				t.Fatalf("content=%s", store.content)
			}
		})
	}
}

func TestDailyCardRepairNotesUnreadAndDropsChangedConclusions(t *testing.T) {
	p, store, messenger := dailyRepairFixture(t)
	messenger.fail["om_second"] = errors.New("unavailable")
	if _, err := p.repairDailyCards(context.Background(), store, messenger, time.Now(), dailyCardRepairUpdate, nil, time.Millisecond); err != nil || !strings.Contains(store.content, "周一评审（发送前未能再次核对原消息）") {
		t.Fatalf("err=%v content=%s", err, store.content)
	}
	p, store, messenger = dailyRepairFixture(t)
	for id, m := range messenger.rows {
		m.Deleted = true
		messenger.rows[id] = m
	}
	r, err := p.repairDailyCards(context.Background(), store, messenger, time.Now(), dailyCardRepairUpdate, nil, time.Millisecond)
	if err != nil || r.Skipped != 1 || len(messenger.calls) != 0 || len(store.recorded) != 0 {
		t.Fatalf("recalled discussion must not return: %+v calls=%v", r, messenger.calls)
	}
}

func TestDailyCardRepairFailuresNeverLoseOrRecordAnUnsentCard(t *testing.T) {
	p, store, messenger := dailyRepairFixture(t)
	messenger.updateErr = errors.New("not updatable")
	if r, _ := p.repairDailyCards(context.Background(), store, messenger, time.Now(), dailyCardRepairUpdate, nil, time.Millisecond); r.Failed != 1 || len(store.recorded) != 0 {
		t.Fatalf("failed update was recorded: %+v", r)
	}
	p, store, messenger = dailyRepairFixture(t)
	messenger.sendErr = errors.New("send failed")
	if r, _ := p.repairDailyCards(context.Background(), store, messenger, time.Now(), dailyCardRepairReplace, nil, time.Millisecond); r.Failed != 1 || len(messenger.calls) != 1 || len(store.recorded) != 0 {
		t.Fatalf("old notice must stay when the new card failed: %v", messenger.calls)
	}
}

func TestDailyCardRepairStaysOffWithoutExactDateAndMode(t *testing.T) {
	for _, c := range []struct {
		date, mode string
		on, bad    bool
	}{{"", "", false, false}, {"", "update", false, false}, {"2026-12-02", "", false, true}, {"2026-12-02", "send", false, true}, {"12-02", "update", false, true}, {"2026-12-02", "update", true, false}, {"2026-12-02", "replace", true, false}} {
		d, err := dailyCardRepairDate(config.LarkAbeeConf{DailySummaryCardRepairDate: c.date, DailySummaryCardRepairMode: c.mode})
		if (err != nil) != c.bad || (err == nil && !d.IsZero()) != c.on {
			t.Fatalf("%+v date=%s err=%v", c, d, err)
		}
	}
}
