package logic

import (
	"context"
	"errors"
	"testing"
	"time"
)

type reactionRecallStore struct{ calls int }

func (f *reactionRecallStore) ObserveSourceRecall(context.Context, string, string) (bool, error) {
	f.calls++
	return true, nil
}
func TestReactionRecallObserverComposesAndDoesNotDependOnTodoCreation(t *testing.T) {
	r, _, _, _ := reactionReconcileFixture()
	s := &reactionRecallStore{}
	priorCalls := 0
	priorErr := errors.New("daily failed")
	observer := newAbeeReactionRecallObserver(func(context.Context, string, string, time.Time) error { priorCalls++; return priorErr }, r, s)
	if err := observer(context.Background(), "oc_group", "om_source", time.Now()); !errors.Is(err, priorErr) || s.calls != 1 || priorCalls != 1 {
		t.Fatal("previous error lost recall invalidation")
	}
	if err := observer(context.Background(), "oc_other", "om_source", time.Now()); !errors.Is(err, priorErr) || s.calls != 1 || priorCalls != 2 {
		t.Fatal("scope or existing handler changed")
	}
	observer = newAbeeReactionRecallObserver(nil, r, s)
	if err := observer(context.Background(), "oc_group", "om_source", time.Now()); err != nil || s.calls != 2 {
		t.Fatal("reaction-only mode did not consume recall")
	}
	r.authorize = func(context.Context, string) (int, error) { return 0, errors.New("unknown membership") }
	if err := observer(context.Background(), "oc_group", "om_source", time.Now()); err == nil || s.calls != 2 {
		t.Fatal("unknown membership accepted")
	}
}
