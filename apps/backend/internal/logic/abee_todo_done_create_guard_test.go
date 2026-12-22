package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"testing"
	"time"
)

type doneCreateReaderFake struct {
	onRead    func()
	reactions []larkopenapi.MessageReaction
	err       error
}

func (r doneCreateReaderFake) ListMessageReactions(context.Context, string, int) ([]larkopenapi.MessageReaction, error) {
	if r.onRead != nil {
		r.onRead()
	}
	return r.reactions, r.err
}
func TestAbeeTodoCreationWaitsForDoneConsumption(t *testing.T) {
	now := time.Now().UTC()
	item := repo.AbeeTodoItem{SourceMessageID: "om", SourceVersion: "v1", AssigneeOpenID: "ou_b"}
	evidence := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{{Handle: "om", Version: "v1", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano)}}}
	reaction := larkopenapi.MessageReaction{ReactionID: "r", ActionTime: timeStringMillis(now.Add(-time.Minute))}
	reaction.Operator.OperatorID = "ou_b"
	reaction.Operator.OperatorType = "user"
	reaction.ReactionType.EmojiType = "DONE"
	for _, scenario := range []string{"new-done", "old-done", "ok", "other-person", "read-error", "empty"} {
		t.Run(scenario, func(t *testing.T) {
			r := doneCreateReaderFake{reactions: []larkopenapi.MessageReaction{reaction}}
			switch scenario {
			case "old-done":
				r.reactions[0].ActionTime = timeStringMillis(now.Add(-2 * time.Hour))
			case "ok":
				r.reactions[0].ReactionType.EmojiType = "OK"
			case "other-person":
				r.reactions[0].Operator.OperatorID = "ou_c"
			case "read-error":
				r.err = errors.New("read failed")
			case "empty":
				r.reactions = nil
			}
			err := RequireAbeeTodoNoUnconsumedDone(context.Background(), r, item, evidence, 100)
			wantBlocked := scenario == "new-done" || scenario == "read-error"
			if (err != nil) != wantBlocked {
				t.Fatal("incorrect create gate", scenario, err)
			}
		})
	}
}

func TestAbeeTodoCreationRejectsReadCrossingDoneWindow(t *testing.T) {
	now := time.Now().UTC()
	clock := now
	settings := abeeTodoDoneSettings{activation: now.Add(-time.Minute), end: now.Add(time.Second), maxItems: 100}
	reader := doneCreateReaderFake{onRead: func() { clock = now.Add(2 * time.Second) }}
	item := repo.AbeeTodoItem{SourceMessageID: "om", AssigneeOpenID: "ou_b"}
	if err := requireAbeeTodoDoneCreateGate(context.Background(), reader, item, AbeeTodoEvidence{}, settings, func() time.Time { return clock }); err == nil {
		t.Fatal("creation escaped window after slow complete-set read")
	}
}

func TestSharedTodoPartialDoneDoesNotBlockCreation(t *testing.T) {
	now := time.Now().UTC()
	item := repo.AbeeTodoItem{SourceMessageID: "om", SourceVersion: "v1", AssigneeOpenID: "ou_a", AssigneeOpenIDs: repo.AbeeTodoOwners{"ou_a", "ou_b"}}
	ev := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{{Handle: "om", Version: "v1", CreatedAt: now.Add(-time.Hour).Format(time.RFC3339Nano)}}}
	a := larkopenapi.MessageReaction{ReactionID: "a", ActionTime: timeStringMillis(now.Add(-time.Minute))}
	a.Operator.OperatorID = "ou_a"
	a.Operator.OperatorType = "user"
	a.ReactionType.EmojiType = "DONE"
	b := a
	b.ReactionID = "b"
	b.Operator.OperatorID = "ou_b"
	if e := RequireAbeeTodoNoUnconsumedDone(context.Background(), doneCreateReaderFake{reactions: []larkopenapi.MessageReaction{a}}, item, ev, 100); e != nil {
		t.Fatal(e)
	}
	if e := RequireAbeeTodoNoUnconsumedDone(context.Background(), doneCreateReaderFake{reactions: []larkopenapi.MessageReaction{a, b}}, item, ev, 100); e == nil {
		t.Fatal("all-owner Done failed to fence create")
	}
	b.ActionTime = timeStringMillis(now.Add(-2 * time.Hour))
	if e := RequireAbeeTodoNoUnconsumedDone(context.Background(), doneCreateReaderFake{reactions: []larkopenapi.MessageReaction{a, b}}, item, ev, 100); e != nil {
		t.Fatal("stale co-owner Done blocked new work", e)
	}
}
