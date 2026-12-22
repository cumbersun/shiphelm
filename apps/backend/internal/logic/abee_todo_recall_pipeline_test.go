package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type recallingTodoSubmitStoreFake struct {
	abeeTodoSubmitStoreFake
	recalledTodoSourceFake
}

func TestAbeeTodoFormalAndDebugReplayUseDurableRecallBeforeReview(t *testing.T) {
	for _, mode := range []string{"daily", "debug"} {
		t.Run(mode, func(t *testing.T) {
			start := time.UnixMilli(1792378800000).Truncate(5 * time.Minute)
			end := start.Add(5 * time.Minute)
			if mode == "daily" {
				batch, _ := ResolveAbeeTodoBatchSchedule(config.LarkAbeeConf{})
				end, _ = batch.cutoffAfter(start, false)
			}
			recalled := todoEvidenceMessage("om_recalled", "旧承诺")
			recalled.CreateTime = millis(start.Add(time.Second).UnixMilli())
			recalled.UpdateTime = millis(end.Add(time.Minute).UnixMilli())
			recalled.Deleted = true
			live := todoEvidenceMessage("om_live", "只是讨论一下")
			live.CreateTime = millis(start.Add(time.Minute).UnixMilli())
			live.UpdateTime = live.CreateTime
			reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{recalled, live}}, contents: []larkopenapi.ChatMessage{live}}
			member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start}}
			items := &recallingTodoSubmitStoreFake{recalledTodoSourceFake: recalledTodoSourceFake{confirmed: true}}
			runs := &abeeTodoRunStoreFake{}
			index := &abeeTodoThreadIndexFake{}
			extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_live","status":"none"}],"candidates":[]}`}
			review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_live","status":"checked"}],"verdicts":[]}`}
			input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: mode, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
			clock := func() time.Time { return end.Add(2 * time.Minute) }
			var result AbeeTodoProcessResult
			var err error
			if mode == "debug" {
				run := AbeeTodoDebugRun{RunID: "recall-replay", ChatIDs: []string{"oc_group"}, WindowStart: start, WindowEnd: end, CreateAfter: end.Add(5 * time.Minute)}
				input.DebugRunID = run.RunID
				input.DebugCreateAfter = run.CreateAfter
				result, err = RunAbeeTodoDebugGroup(context.Background(), "oc_group", run, member, abeeTodoBindingFake{scope: "unbound"}, reader, index, runs, items, extract, review, input, clock)
			} else {
				var processed bool
				result, processed, err = RunAbeeTodoFormalGroup(context.Background(), "oc_group", member, abeeTodoBindingFake{scope: "unbound"}, reader, index, &abeeTodoProgressFake{cursor: start}, runs, items, extract, review, input, clock)
				if !processed {
					t.Fatal("formal replay did not finish its window")
				}
			}
			if err != nil || result.Disposition != "no_todo" || !runs.recorded || items.called || len(items.calls) != 1 || items.calls[0] != [4]string{"test", "abee-dev", "oc_group", "om_recalled"} {
				t.Fatalf("replay bypassed recall or created intent: result=%+v calls=%+v run=%+v err=%v", result, items.calls, runs, err)
			}
		})
	}
}
