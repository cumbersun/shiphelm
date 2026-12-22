package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoFormalDoesNotCollectBetweenTwiceDailyCutoffs(t *testing.T) {
	cursor := time.Date(2026, 11, 6, 12, 0, 0, 0, abeeDailyZone)
	for _, elapsed := range []time.Duration{5 * time.Minute, time.Hour, 11*time.Hour + 59*time.Minute} {
		_, _, ready, err := NextAbeeTodoFormalWindow(cursor, cursor.Add(elapsed))
		if err != nil || ready {
			t.Fatalf("must not collect/model-process open half-day at %s: ready=%v err=%v", cursor.Add(elapsed), ready, err)
		}
	}
	start, end, ready, err := NextAbeeTodoFormalWindow(cursor, cursor.Add(12*time.Hour))
	if err != nil || !ready || !start.Equal(cursor) || !end.Equal(cursor.Add(12*time.Hour)) {
		t.Fatalf("closed batch %s..%s ready=%v err=%v", start, end, ready, err)
	}
}

func TestAbeeTodoBatchConfiguredClocksAndOldQueueFence(t *testing.T) {
	s, err := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	if err != nil {
		t.Fatal(err)
	}
	parse := func(v string) time.Time {
		t, e := time.Parse(time.RFC3339, v)
		if e != nil {
			panic(e)
		}
		return t
	}
	for _, tc := range []struct {
		now  string
		open bool
	}{
		{"2026-11-07T06:00:00+08:00", false},
		{"2026-11-07T08:39:59+08:00", false},
		{"2026-11-07T08:40:00+08:00", true},
		{"2026-11-07T12:00:00+08:00", false},
		{"2026-11-07T13:00:00+08:00", true},
		{"2026-11-07T00:40:00Z", true},
	} {
		if got := s.DispatchOpen(parse(tc.now)); got != tc.open {
			t.Fatalf("%s open=%v want=%v", tc.now, got, tc.open)
		}
	}
	test, err := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{TodoBatchCollectAt: []string{"16:20", "16:40"}, TodoBatchSendAt: []string{"16:30", "16:50"}})
	if err != nil {
		t.Fatal(err)
	}
	cursor := parse("2026-11-06T16:00:00+08:00")
	for _, want := range []string{"2026-11-06T16:20:00+08:00", "2026-11-06T16:40:00+08:00"} {
		end := parse(want)
		if _, _, ready, e := NextAbeeTodoFormalWindow(cursor, end.Add(-time.Second), test); e != nil || ready {
			t.Fatal("early collection", e)
		}
		start, got, ready, e := NextAbeeTodoFormalWindow(cursor, end, test)
		if e != nil || !ready || !start.Equal(cursor) || !got.Equal(end) || !test.SendAfter(end).Equal(end.Add(10*time.Minute)) {
			t.Fatalf("configured test batch=%s..%s %v %v", start, got, ready, e)
		}
		cursor = end
	}
	for _, conf := range []config.LarkAbeeConf{
		{TodoBatchCollectAt: []string{"00:00"}},
		{TodoBatchCollectAt: []string{"12:00", "00:00"}, TodoBatchSendAt: []string{"13:00", "08:40"}},
		{TodoBatchCollectAt: []string{"00:00", "12:00"}, TodoBatchSendAt: []string{"12:00", "13:00"}},
		{TodoBatchCollectAt: []string{"0:00", "12:00"}, TodoBatchSendAt: []string{"08:40", "13:00"}},
	} {
		if _, e := ResolveAbeeTodoBatchSchedule(conf); e == nil {
			t.Fatal("invalid schedule accepted")
		}
	}
}

func TestAbeeTodoBatchDispatchPreventsLegacyClaimsButKeepsCleanup(t *testing.T) {
	conf := config.LarkAbeeConf{TodoEnabled: true, TodoContractDigest: strings.Repeat("a", 64), TodoTaskDispatchEnabled: true, TodoTaskCleanupEnabled: true, TodoTaskAppLinkHost: "applink.larksuite.com"}
	for _, clock := range []struct {
		hour, min int
		open      bool
	}{{6, 0, false}, {8, 39, false}, {8, 40, true}, {12, 0, false}, {12, 59, false}, {13, 0, true}} {
		now := time.Date(2026, 11, 7, clock.hour, clock.min, 0, 0, abeeDailyZone)
		input, _, err := ResolveAbeeTodoTaskDispatch(context.Background(), nil, "prod", "prod-app", conf, now)
		if err != nil || input.CreateEnabled != clock.open {
			t.Fatalf("dispatch=%+v err=%v", input, err)
		}
		store := &abeeTodoTaskTickStoreFake{}
		sender := &abeeTodoTaskTickSenderFake{}
		_, err = RunAbeeTodoTaskTick(context.Background(), store, sender, func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
			t.Fatal("unexpected preflight")
			return AbeeTodoEvidence{}, nil
		}, input)
		want := 0
		if clock.open {
			want = 1
		}
		if err != nil || store.createClaims != want || store.deleteClaims != 1 || store.recoveries != 4 {
			t.Fatalf("claims=%d cleanup=%d recovery=%d err=%v", store.createClaims, store.deleteClaims, store.recoveries, err)
		}
	}
}

func TestAbeeTodoFormalLateReviewStaysInMessageBatch(t *testing.T) {
	schedule, err := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ start, review, want string }{
		{"2026-11-06T12:00:00+08:00", "2026-11-07T00:15:00+08:00", "2026-11-07T08:40:00+08:00"},
		{"2026-11-07T00:00:00+08:00", "2026-11-07T12:15:00+08:00", "2026-11-07T13:00:00+08:00"},
		{"2026-11-07T00:00:00+08:00", "2026-11-07T14:15:00+08:00", "2026-11-07T14:15:01+08:00"},
	} {
		review, _ := time.Parse(time.RFC3339, tc.review)
		want, _ := time.Parse(time.RFC3339, tc.want)
		got, e := abeeTodoReviewedBatchCreateAfter(AbeeTodoEvidence{WindowStart: tc.start}, AbeeTodoAgentRunInput{BatchSchedule: &schedule}, review)
		if e != nil || !got.Equal(want) {
			t.Fatalf("start=%s review=%s got=%s want=%s err=%v", tc.start, tc.review, got, want, e)
		}
	}
}

func TestAbeeTodoFormalTestUsesSameScheduleAndExpires(t *testing.T) {
	conf := config.LarkAbeeConf{TodoEnabled: true, TodoContractDigest: strings.Repeat("a", 64), TodoTaskDispatchEnabled: true, TodoTaskCleanupEnabled: true, TodoTaskAppLinkHost: "applink.larksuite.com", TodoBatchCollectAt: []string{"16:20", "16:40"}, TodoBatchSendAt: []string{"16:30", "16:50"}, TodoBatchTestStart: "2026-11-06T16:00:00+08:00", TodoBatchTestEnd: "2026-11-06T16:40:00+08:00"}
	for _, tc := range []struct {
		clock string
		open  bool
	}{{"16:19", false}, {"16:29", false}, {"16:30", true}, {"16:40", false}, {"16:50", true}, {"17:50", false}} {
		now, _ := time.Parse(time.RFC3339, "2026-11-06T"+tc.clock+":00+08:00")
		in, _, e := ResolveAbeeTodoTaskDispatch(context.Background(), nil, "test", "test-app", conf, now)
		if e != nil || in.RunKind != "daily" || in.CreateEnabled != tc.open || !in.CleanupEnabled {
			t.Fatalf("%s input=%+v err=%v", tc.clock, in, e)
		}
	}
	if _, _, e := abeeTodoBatchTestBounds("prod", conf); e == nil {
		t.Fatal("test bounds leaked into prod")
	}
	conf.TodoBatchTestEnd = "2026-11-06T16:41:00+08:00"
	if _, _, e := abeeTodoBatchTestBounds("test", conf); e == nil {
		t.Fatal("partial final batch accepted")
	}
}

func TestAbeeTodoBatchTestDoneUsesFormalScope(t *testing.T) {
	c := config.LarkAbeeConf{TodoEnabled: true, TodoDoneEnabled: true, MessageReactionsEnabled: true, TodoContractDigest: "contract", TodoDoneActivationTime: "2026-11-06T00:00:00+08:00", TodoBatchCollectAt: []string{"17:20", "17:40"}, TodoBatchSendAt: []string{"17:30", "17:50"}, TodoBatchTestStart: "2026-11-06T17:00:00+08:00", TodoBatchTestEnd: "2026-11-06T17:40:00+08:00"}
	now, _ := time.Parse(time.RFC3339, "2026-11-06T17:35:00+08:00")
	s, err := resolveAbeeTodoDoneSettings("test", "app", c, now)
	if err != nil {
		t.Fatal(err)
	}
	if !s.writesAllowed(now) || s.writesAllowed(now.Add(2*time.Hour)) {
		t.Fatal("formal test Done not bounded")
	}
	if !abeeTodoDoneCreationInScope(repo.AbeeTodoItem{Environment: "test", RunKind: "daily"}, c) {
		t.Fatal("formal test bypassed Done guard")
	}
	if abeeTodoDoneCreationInScope(repo.AbeeTodoItem{Environment: "test", RunKind: "debug", DebugRunID: "old"}, c) {
		t.Fatal("debug task entered formal scope")
	}
	c.TodoBatchTestEnd = ""
	if _, err := resolveAbeeTodoDoneSettings("test", "app", c, now); err == nil {
		t.Fatal("unbounded test Done allowed")
	}
}
