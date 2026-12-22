package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

// A retry of the meeting must not turn its real same-window reply into
// read-only background, silently removing accepted participant/agenda details.
func TestTodoRetryRetainsRelatedWindowFamilyButNotIndependentActions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		frozen int
		target string
		family bool
	}{
		{"new_root", 0, "om_meeting", true}, {"new_reply", 0, "om_detail", true}, {"frozen_new", 4, "om_meeting", true}, {"legacy_receipt", 3, "om_meeting", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end := todoEvidenceWindow()
			root := todoEvidenceMessage("om_meeting", "我约一场通知复盘会，明天14点")
			reply := todoEvidenceMessage("om_detail", "同一场复盘会补上Sally，议程加上错误提示和回退")
			reply.RootID = root.MessageID
			reply.ParentID = root.MessageID
			reply.ThreadID = "omt_meeting"
			root.ThreadID = reply.ThreadID
			independent := todoEvidenceMessage("om_independent", "我另外整理接口清单")
			reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{root, reply, independent}}, contents: []larkopenapi.ChatMessage{root, reply, independent}}
			sink := &todoFailureRecorderFake{}
			group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
			members := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
			in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "app", RunKind: "debug", DebugRunID: "campaign", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: time.Minute, ResourceFailures: sink, RetrySourceIDs: []string{tc.target}, FrozenIsolationVersion: tc.frozen}
			e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, members, in, func() time.Time { return end.Add(time.Minute) })
			if err != nil {
				t.Fatal(err)
			}
			primary := map[string]bool{}
			for _, s := range e.Sources {
				primary[s.Handle] = true
			}
			readonly := map[string]bool{}
			for _, id := range e.ReadOnlySourceHandles {
				readonly[id] = true
			}
			if tc.family {
				if !primary[root.MessageID] || !primary[reply.MessageID] || readonly[reply.MessageID] {
					t.Fatalf("related reply was demoted during retry: primary=%v readonly=%v", primary, readonly)
				}
				c := AbeeTodoExtractCandidate{SourceHandle: root.MessageID, SourceSenderOpenID: root.Sender.ID, Decision: "create", Supplements: []AbeeTodoSupplement{{SourceHandle: reply.MessageID, Quote: "同一场复盘会补上Sally，议程加上错误提示和回退"}}}
				if err := validateAbeeTodoSupplements(e, c); err != nil {
					t.Fatal("family cannot retain real supplement", err)
				}
			} else if len(primary) != 1 || !primary[tc.target] {
				t.Fatal("historical frozen receipt changed")
			}
			if primary[independent.MessageID] || !readonly[independent.MessageID] {
				t.Fatal("independent action was reopened")
			}
		})
	}
}

func TestTodoPrecheckRetryKeepsReviewedBareSupplementDependencies(t *testing.T) {
	for _, valid := range []bool{true, false} {
		t.Run(map[bool]string{true: "reviewed_exact_item", false: "different_action_receipt"}[valid], func(t *testing.T) {
			now := time.Now().UTC()
			item := repo.AbeeTodoItem{ID: "item", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", RunID: "run", Status: "PRECHECKING", SourceMessageID: "om_meeting", SourceItemKey: "key", SourceVersion: "version", RecognizedAt: now}
			key := "key"
			if !valid {
				key = "another-item"
			}
			run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: item.RunKind, DebugRunID: item.DebugRunID, WindowStart: now.Add(-20 * time.Minute), WindowEnd: now.Add(-10 * time.Minute), ReviewedAt: now, SubmittedAt: &now, ReviewDisposition: "ready", ResourcePartition: `{"candidate_receipts":[{"source_message_id":"om_meeting","source_version":"version","item_key":"` + key + `","supplement_source_ids":["om_bare_detail"]}]}`}
			recorder := &todoFailureRecorderFake{}
			if err := queueAbeeTodoPrecheckRefresh(context.Background(), item, abeeTodoPreflightRun{run}, recorder); err != nil {
				t.Fatal(err)
			}
			if recorder.failures["om_meeting"] == "" || (recorder.failures["om_bare_detail"] != "") != valid {
				t.Fatalf("reviewed bare dependency missing or borrowed from another action: %v", recorder.failures)
			}
		})
	}
}

func TestTodoSupplementReceiptRetainsBareDependencyAfterRestart(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	runs := repo.NewAbeeTodoRunRepository(db)
	items := repo.NewAbeeTodoRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	run := repo.AbeeTodoRun{Environment: "test", AppID: "supplement-family-pg", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "campaign", WindowStart: now.Add(-20 * time.Minute), WindowEnd: now.Add(-10 * time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	id, err := runs.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	item := repo.AbeeTodoItem{Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: run.RunKind, DebugRunID: run.DebugRunID, SourceMessageID: "om_meeting", SourceVersion: "version", Summary: "约通知复盘会", Description: "补充原文：同一会议加Sally和回退议程", AssigneeOpenID: "ou_owner", DueDate: now.Add(24 * time.Hour).Format(time.DateOnly), RecognizedAt: now, CreateAfter: now.Add(10 * time.Minute)}
	saved, err := items.SubmitReviewedRun(ctx, id, run.Environment, run.AppID, run.EvidenceDigest, strings.Repeat("c", 64), []repo.AbeeTodoSubmission{{CandidateHandle: "c1", EvidenceQuote: "我约通知复盘会", SupplementSourceIDs: []string{"om_bare_detail"}, Item: item}})
	if err != nil || len(saved) != 1 {
		t.Fatal(err)
	}
	restarted := repo.NewAbeeTodoRepository(db)
	receipts, err := restarted.SubmittedCandidateReceipts(ctx, run.Environment, run.AppID, run.ChatID, run.RunKind, run.DebugRunID, 3, []string{item.SourceMessageID})
	if err != nil || len(receipts[item.SourceMessageID]) != 1 {
		t.Fatal("dependency receipt missing", err)
	}
	receipt := receipts[item.SourceMessageID][0]
	if len(receipt.SupplementSourceIDs) != 1 || receipt.SupplementSourceIDs[0] != "om_bare_detail" {
		t.Fatal("supplement dependency lost in persistent JSON")
	}
	foreign, err := restarted.SubmittedCandidateReceipts(ctx, run.Environment, run.AppID, "oc_other", run.RunKind, run.DebugRunID, 3, []string{item.SourceMessageID})
	if err != nil || len(foreign) != 0 {
		t.Fatal("dependency crossed group scope", err)
	}
}
