package logic

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestAbeeTodoDebugCollectionAndDispatchShareGroupBound(t *testing.T) {
	for _, count := range []int{26, 64, 65} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			start := time.UnixMilli(1792378800000).Add(-time.Minute)
			end := start.Add(10 * time.Minute)
			ids := []string{"oc_allowed"}
			for len(ids) < count {
				ids = append(ids, fmt.Sprintf("oc_group_%d", len(ids)))
			}
			joined := make([]larkopenapi.ChatSummary, len(ids))
			for i, id := range ids {
				joined[i].ChatID = id
			}
			conf := config.LarkAbeeConf{TodoDebugEnabled: true, TodoDebugRunID: "group-bound",
				TodoDebugChatIDs: ids, TodoDebugWindowStart: start.Format(time.RFC3339),
				TodoDebugWindowEnd: end.Format(time.RFC3339), TodoDebugCreateAfter: end.Add(10 * time.Minute).Format(time.RFC3339)}
			run, collectErr := BuildAbeeTodoDebugRun("test", conf, joined)
			message := todoEvidenceMessage("om_one", "我明天处理")
			message.ChatID, message.MessagePosition = ids[0], "12"
			evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
				ChatID: ids[0], WindowStart: start, WindowEnd: end, Complete: true,
				Messages: []larkopenapi.ChatMessage{message},
			}, AbeeTodoGroupContext{ChatID: ids[0], GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			item := repo.AbeeTodoItem{ID: "item-one", Environment: "test", AppID: "abee-dev", ChatID: ids[0],
				SourceMessageID: "om_one", SourceVersion: evidence.Sources[0].Version, MembershipGeneration: 3,
				RunKind: "debug", DebugRunID: conf.TodoDebugRunID, Summary: "处理登录问题", AssigneeOpenID: "ou_owner",
				DueDate: "2026-10-21", CreateToken: "token-one", Status: "PRECHECKING", Revision: 1,
				RecognizedAt: end, CreateAfter: end.Add(10 * time.Minute)}
			store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: item, promote: true}, due: []repo.AbeeTodoItem{item}}
			sender := &abeeTodoTaskTickSenderFake{}
			result, dispatchErr := RunAbeeTodoTaskTick(context.Background(), store, sender,
				func(context.Context, repo.AbeeTodoItem) (AbeeTodoEvidence, error) { return evidence, nil },
				AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: conf.TodoDebugRunID,
					AllowedChatIDs: ids, CreateEnabled: true, CleanupEnabled: true,
					DebugWindowStart: start, DebugWindowEnd: end, DebugCreateAfter: item.CreateAfter,
					AppLinkHost: "applink.larksuite.com", LeaseSeconds: 120})
			if count > 64 {
				if collectErr == nil || dispatchErr == nil || store.createClaims != 0 || sender.created != 0 {
					t.Fatalf("oversized scope reached side effects: collect=%v dispatch=%v claims=%d creates=%d", collectErr, dispatchErr, store.createClaims, sender.created)
				}
				return
			}
			if collectErr != nil || len(run.ChatIDs) != count || dispatchErr != nil || result.CreateClaims != 1 ||
				sender.created != 1 || store.item.Status != "CREATED" || store.item.TaskGUID != "task-guid" {
				t.Fatalf("accepted collection did not dispatch: groups=%d collect=%v dispatch=%v result=%+v store=%+v", count, collectErr, dispatchErr, result, store.item)
			}
		})
	}
}
