package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeTodoRecallObserverStaysEnabledForCleanupOnly(t *testing.T) {
	if !abeeTodoRecallObserverEnabled(config.LarkAbeeConf{TodoTaskCleanupEnabled: true}) {
		t.Fatal("cleanup-only rollback stopped source recalls")
	}
	if abeeTodoRecallObserverEnabled(config.LarkAbeeConf{}) {
		t.Fatal("all TODO modes disabled still installed source observer")
	}
}

type abeeTodoRecallStoreFake struct {
	calls int
	chat  string
	msg   string
	err   error
}

func (f *abeeTodoRecallStoreFake) CancelSource(_ context.Context, _, _, chatID, messageID string) ([]repo.AbeeTodoItem, error) {
	f.calls++
	f.chat, f.msg = chatID, messageID
	return nil, f.err
}

func TestAbeeTodoRecallObserverComposesWithDailyAndScopesDebug(t *testing.T) {
	store := &abeeTodoRecallStoreFake{}
	dailyCalls := 0
	daily := func(context.Context, string, string, time.Time) error { dailyCalls++; return nil }
	observer := newAbeeTodoRecallObserver(daily, store, "test", "abee-dev", []string{"oc_allowed"})
	if err := observer(context.Background(), "oc_allowed", "om_recalled", time.Now()); err != nil || store.calls != 1 || dailyCalls != 1 || store.chat != "oc_allowed" || store.msg != "om_recalled" {
		t.Fatalf("matching recall store=%+v daily=%d err=%v", store, dailyCalls, err)
	}
	if err := observer(context.Background(), "oc_other", "om_other", time.Now()); err != nil || store.calls != 1 || dailyCalls != 2 {
		t.Fatalf("out-of-scope recall store=%+v daily=%d err=%v", store, dailyCalls, err)
	}
}

func TestAbeeTodoRecallObserverDoesNotLoseCancellationWhenDailyFails(t *testing.T) {
	store := &abeeTodoRecallStoreFake{}
	dailyErr := errors.New("daily index unavailable")
	observer := newAbeeTodoRecallObserver(func(context.Context, string, string, time.Time) error { return dailyErr }, store, "test", "abee-dev", nil)
	err := observer(context.Background(), "oc_group", "om_one", time.Now())
	if !errors.Is(err, dailyErr) || store.calls != 1 {
		t.Fatalf("daily failure skipped TODO tombstone: calls=%d err=%v", store.calls, err)
	}
}
