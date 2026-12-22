package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoProgressFake struct {
	cursor     time.Time
	advanced   bool
	advanceErr error
}

func (f *abeeTodoProgressFake) Cursor(context.Context, string, string, string, int, time.Time) (time.Time, error) {
	return f.cursor, nil
}

func (f *abeeTodoProgressFake) Advance(_ context.Context, _, _, _ string, _ int, start, end time.Time, _ string) error {
	if f.advanceErr != nil {
		return f.advanceErr
	}
	if !start.Equal(f.cursor) || !start.Before(end) {
		return errors.New("wrong progress interval")
	}
	f.advanced = true
	return nil
}

func TestProcessAbeeTodoFormalWindowAdvancesOnlyTerminalReceipt(t *testing.T) {
	start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
	batch, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	end, _ := batch.cutoffAfter(start, false)
	message := todoEvidenceMessage("om_one", "只是讨论一下")
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{message}},
		AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	progress := &abeeTodoProgressFake{cursor: start}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily",
		ContractDigest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", MembershipMaxAge: 5 * time.Minute}
	now := func() time.Time { return end.Add(time.Minute) }
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	sources := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	result, err := ProcessAbeeTodoFormalWindow(context.Background(), progress, member, sources, runs, items,
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`},
		&abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`},
		evidence, input, start, now)
	if err != nil || result.Disposition != "no_todo" || !progress.advanced {
		t.Fatalf("terminal progress=%+v advanced=%v err=%v", result, progress.advanced, err)
	}
	progress.advanced = false
	progress.cursor = start.Add(-5 * time.Minute)
	if _, err := ProcessAbeeTodoFormalWindow(context.Background(), progress, member, sources, runs, items, nil, nil, evidence, input, start, now); err == nil || progress.advanced {
		t.Fatal("noncontiguous evidence advanced progress")
	}
	progress.cursor = start
	progress.advanceErr = errors.New("database unavailable")
	if _, err := ProcessAbeeTodoFormalWindow(context.Background(), progress, member, sources, runs, items, nil, nil, evidence, input, start, now); err == nil || progress.advanced {
		t.Fatal("progress failure was hidden")
	}
}
