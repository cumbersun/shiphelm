package logic

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type reactionReconcileAPI struct {
	message   larkopenapi.ChatMessage
	items     []larkopenapi.MessageReaction
	err       error
	reads     int
	afterRead func()
}

func (f *reactionReconcileAPI) GetMessageContents(context.Context, string) ([]larkopenapi.ChatMessage, error) {
	return []larkopenapi.ChatMessage{f.message}, nil
}
func (f *reactionReconcileAPI) ListMessageReactions(_ context.Context, _ string, limit int) ([]larkopenapi.MessageReaction, error) {
	f.reads++
	if f.afterRead != nil {
		f.afterRead()
	}
	if limit != 100 {
		return nil, errors.New("wrong budget")
	}
	return f.items, f.err
}

type reactionReconcileStore struct {
	receipts   []repo.AbeeReactionReceipt
	snapshots  [][]byte
	retries    []string
	superseded bool
	recalled   int
}

func (f *reactionReconcileStore) Observe(_ context.Context, e repo.AbeeReactionReceipt) (bool, error) {
	f.receipts = append(f.receipts, e)
	return true, nil
}
func (f *reactionReconcileStore) Complete(_ context.Context, _ repo.AbeeReactionClaim, b []byte) (bool, error) {
	f.snapshots = append(f.snapshots, b)
	return !f.superseded, nil
}

func TestReactionReconcilePreservesActorsAndRejectsSupersededCommit(t *testing.T) {
	r, a, s, c := reactionReconcileFixture()
	if err := json.Unmarshal([]byte(`[{"reaction_id":"r2","operator":{"operator_id":"ou_b","operator_type":"user"},"reaction_type":{"emoji_type":"custom_done"},"action_time":"2000"},{"reaction_id":"r1","operator":{"operator_id":"ou_a","operator_type":"user"},"reaction_type":{"emoji_type":"OK"},"action_time":"1000"}]`), &a.items); err != nil {
		t.Fatal(err)
	}
	if err := r.refresh(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	var got []larkopenapi.MessageReaction
	if json.Unmarshal(s.snapshots[0], &got) != nil || len(got) != 2 || got[0].Operator.OperatorID != "ou_a" || got[1].ReactionType.EmojiType != "custom_done" {
		t.Fatal("actor/time/custom emoji evidence lost")
	}
	s.superseded = true
	if err := r.refresh(context.Background(), c); err == nil {
		t.Fatal("stale generation reported applied")
	}
}

func TestReactionReconcileRecallDuringReadDoesNotCommit(t *testing.T) {
	r, a, s, c := reactionReconcileFixture()
	a.afterRead = func() { a.message.Deleted = true }
	if err := r.refresh(context.Background(), c); err == nil || len(s.snapshots) != 0 || len(s.retries) != 0 || s.recalled != 1 {
		t.Fatal("recalled source applied")
	}
}
func (f *reactionReconcileStore) Retry(_ context.Context, _ repo.AbeeReactionClaim, _ time.Duration, code string) (bool, error) {
	f.retries = append(f.retries, code)
	return true, nil
}

func (f *reactionReconcileStore) CompleteRecalled(context.Context, repo.AbeeReactionClaim) (bool, error) {
	f.recalled++
	return !f.superseded, nil
}
func reactionReconcileFixture() (*abeeReactionReconciler, *reactionReconcileAPI, *reactionReconcileStore, repo.AbeeReactionClaim) {
	a := &reactionReconcileAPI{message: larkopenapi.ChatMessage{MessageID: "om_source", ChatID: "oc_group"}}
	s := &reactionReconcileStore{}
	r := &abeeReactionReconciler{environment: "test", appID: "app_dev", chatIDs: []string{"oc_group"}, maxItems: 100, api: a, store: s, authorize: func(context.Context, string) (int, error) { return 1, nil }}
	c := repo.AbeeReactionClaim{Environment: "test", AppID: "app_dev", ChatID: "oc_group", MessageID: "om_source", Generation: 1, LeaseID: "lease"}
	return r, a, s, c
}
func TestReactionObserveResolvesOriginalBeforePersisting(t *testing.T) {
	r, a, s, _ := reactionReconcileFixture()
	e := larkabee.ReactionEvent{EventID: "event", AppID: "app_dev", MessageID: "om_source", OperatorID: "ou_assignee", OperatorType: "user", EmojiType: "CUSTOM_DONE", ActionTime: time.UnixMilli(1000), Removed: true}
	if err := r.observe(context.Background(), e); err != nil || len(s.receipts) != 1 || s.receipts[0].ChatID != "oc_group" || !s.receipts[0].Removed {
		t.Fatalf("receipt missing: %v %#v", err, s.receipts)
	}
	a.message.Deleted = true
	if err := r.observe(context.Background(), e); err != nil || len(s.receipts) != 1 {
		t.Fatal("recalled original must not retry reaction notification")
	}
	a.message.Deleted = false
	a.message.ChatID = "oc_other"
	if err := r.observe(context.Background(), e); err != nil || len(s.receipts) != 1 {
		t.Fatal("out-of-scope event must be acknowledged without persistence")
	}
	a.message.ChatID = "oc_group"
	r.authorize = func(context.Context, string) (int, error) { return 0, errors.New("left group") }
	if err := r.observe(context.Background(), e); err == nil || len(s.receipts) != 1 {
		t.Fatal("inactive group accepted")
	}
}
func TestReactionReconcileFailedReadNeverCommitsEmptySet(t *testing.T) {
	r, a, s, c := reactionReconcileFixture()
	a.err = errors.New("remote unavailable")
	if err := r.refresh(context.Background(), c); err == nil || len(s.snapshots) != 0 || len(s.retries) != 1 {
		t.Fatalf("failure became authoritative: %v %#v", err, s)
	}
	a.err = nil
	if err := r.refresh(context.Background(), c); err != nil || len(s.snapshots) != 1 || string(s.snapshots[0]) != "[]" {
		t.Fatalf("successful empty set lost: %v %#v", err, s)
	}
}
func TestReactionReconcileRechecksScopeAfterRead(t *testing.T) {
	r, a, s, c := reactionReconcileFixture()
	calls := 0
	r.authorize = func(context.Context, string) (int, error) {
		calls++
		if calls > 1 {
			return 0, errors.New("removed")
		}
		return 1, nil
	}
	if err := r.refresh(context.Background(), c); err == nil || a.reads != 1 || len(s.snapshots) != 0 {
		t.Fatal("membership change committed snapshot")
	}
	c.AppID = "other"
	a.reads = 0
	if err := r.refresh(context.Background(), c); err == nil || a.reads != 0 {
		t.Fatal("foreign app read")
	}
}
func TestReactionReconcileRejectsDeletedOrMismatchedOriginal(t *testing.T) {
	for _, mutate := range []func(*reactionReconcileAPI){func(a *reactionReconcileAPI) { a.message.Deleted = true }, func(a *reactionReconcileAPI) { a.message.MessageID = "om_child" }, func(a *reactionReconcileAPI) { a.message.ChatID = "oc_other" }} {
		r, a, s, c := reactionReconcileFixture()
		mutate(a)
		if err := r.refresh(context.Background(), c); err == nil || a.reads != 0 || len(s.snapshots) != 0 {
			t.Fatal("invalid original became snapshot")
		}
	}
}

func TestReactionReconcileRejoinDuringReadInvalidatesSnapshot(t *testing.T) {
	r, _, s, c := reactionReconcileFixture()
	generation := 0
	r.authorize = func(context.Context, string) (int, error) { generation++; return generation, nil }
	if err := r.refresh(context.Background(), c); err == nil || len(s.snapshots) != 0 {
		t.Fatal("rejoined generation accepted old authorization")
	}
}
