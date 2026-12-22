package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type todoRevisionSubmitStore struct {
	abeeTodoSubmitStoreFake
	existing []repo.AbeeTodoItem
}

func (s *todoRevisionSubmitStore) SourceEditItems(context.Context, repo.AbeeTodoSourceRecheck) ([]repo.AbeeTodoItem, error) {
	return s.existing, nil
}
func (s *todoRevisionSubmitStore) SourceEditForVersion(context.Context, string, string, string, string) (*repo.AbeeTodoEditIntent, error) {
	return nil, nil
}

type todoRevisionIndex struct {
	abeeTodoThreadIndexFake
	todoFailureRecorderFake
}

func TestTodoPostWindowEditWithoutItemIsReviewedAtActualRevisionTime(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_revised", "我来整理菜单键盘路径说明")
	m.UpdateTime = timeStringMillis(end.Add(time.Minute))
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, contents: []larkopenapi.ChatMessage{m}}
	pending, _ := json.Marshal(map[string]string{m.MessageID: "SOURCE_CHANGED_AFTER_WINDOW"})
	claim := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "revision", WindowStart: start, WindowEnd: end, FailedSources: pending, AttemptCount: 2}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	index := &todoRevisionIndex{abeeTodoThreadIndexFake: abeeTodoThreadIndexFake{ready: true}}
	runs, items := &abeeTodoRunStoreFake{}, &todoRevisionSubmitStore{}
	x := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_revised","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_revised","evidence_quote":"我来整理菜单键盘路径说明","action":"整理菜单键盘路径说明","decision":"create","assignee_kind":"absent"}]}`}
	r := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_revised","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来整理菜单键盘路径说明","reason":"明确本人承诺"}]}`}
	in := AbeeTodoAgentRunInput{Environment: claim.Environment, AppID: claim.AppID, RunKind: claim.RunKind, DebugRunID: claim.DebugRunID, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: time.Hour, DebugCreateDelay: 10 * time.Minute}
	got, err := processAbeeTodoResourceRetryPart(context.Background(), claim, membership, abeeTodoBindingFake{scope: "unbound"}, reader, index, runs, items, x, r, in)
	if err != nil || !items.called || len(items.items) != 1 || len(got) != 0 {
		t.Fatalf("latest revision never reached real review/submission: err=%v pending=%v items=%d", err, got, len(items.items))
	}
	if !runs.frozen.WindowStart.Equal(end.Add(time.Minute)) || !runs.frozen.WindowEnd.Equal(end.Add(time.Minute+time.Second)) || runs.frozen.SourceEditMessageID != "" {
		t.Fatalf("revision was passed off as old-window content or existing Task edit: %+v", runs.frozen)
	}
	if !strings.Contains(x.prompt, `"updated_at"`) || !strings.Contains(x.prompt, `"created_at"`) || items.items[0].Item.SourceVersion == "" || !items.items[0].Item.CreateAfter.Equal(items.items[0].Item.RecognizedAt.Add(10*time.Minute)) {
		t.Fatal("source identity/times or fresh review buffer lost")
	}
}

func TestTodoUnsubmittedRevisionRefusesExistingItemsAndUnprovenScope(t *testing.T) {
	for _, mode := range []string{"unknown", "pending", "created", "done", "wrong_chat", "future", "wrong_create", "no_coverage", "wrong_app"} {
		t.Run(mode, func(t *testing.T) {
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_edit", "我来整理菜单说明")
			m.UpdateTime = timeStringMillis(end.Add(time.Minute))
			reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, contents: []larkopenapi.ChatMessage{m}}
			failed, _ := json.Marshal(map[string]string{m.MessageID: "SOURCE_CHANGED_AFTER_WINDOW"})
			claim := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "revision", WindowStart: start, WindowEnd: end, FailedSources: failed}
			store := &todoRevisionSubmitStore{}
			index := &todoRevisionIndex{abeeTodoThreadIndexFake: abeeTodoThreadIndexFake{ready: true}}
			in := AbeeTodoAgentRunInput{Environment: claim.Environment, AppID: claim.AppID, RunKind: claim.RunKind, DebugRunID: claim.DebugRunID, MembershipMaxAge: time.Hour}
			clock := func() time.Time { return end.Add(time.Hour) }
			switch mode {
			case "unknown", "pending", "created", "done":
				store.existing = []repo.AbeeTodoItem{{Status: strings.ToUpper(mode)}}
			case "wrong_chat":
				reader.contents[0].ChatID = "oc_other"
			case "future":
				reader.contents[0].UpdateTime = timeStringMillis(clock().Add(time.Hour))
			case "wrong_create":
				reader.contents[0].CreateTime = timeStringMillis(start.Add(-time.Hour))
			case "no_coverage":
				index.ready = false
			case "wrong_app":
				in.AppID = "other"
			}
			member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
			_, handled, err := collectAbeeTodoUnsubmittedRevision(context.Background(), claim, reader, index, store, member, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, in, clock)
			if handled && err == nil {
				t.Fatal("unsafe revision authorized a new first-create path")
			}
		})
	}
}

func TestTodoRevisionCreationGateUsesFrozenCoordinatesAndStillRejectsNewEdits(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_edit", "我来整理菜单说明")
	m.UpdateTime = timeStringMillis(end.Add(time.Minute))
	start, end = end.Add(time.Minute), end.Add(time.Minute+time.Second)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, contents: []larkopenapi.ChatMessage{m}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	clock := func() time.Time { return end.Add(time.Hour) }
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "revision", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, IndexedMessageIDs: []string{m.MessageID}, RetrySourceIDs: []string{m.MessageID}, RetryAttempt: 2, MembershipMaxAge: time.Hour, ResourceFailures: abeeTodoReadOnlyResourceFailures{}}, clock)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := e.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{ID: "item", RunID: "revision-run", Environment: "test", AppID: "abee-dev", ChatID: group.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "revision", SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, Status: "PRECHECKING", RecognizedAt: reviewed}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: item.RunKind, DebugRunID: item.DebugRunID, WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted, ResourcePartition: abeeTodoResourcePartitionJSON(e)}
	check := func() error {
		_, err := RequireAbeeTodoCreationEvidence(context.Background(), item, abeeTodoPreflightRun{run}, member, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, "contract", clock, time.Hour)
		return err
	}
	if err = check(); err != nil {
		t.Fatalf("HTTP create-time history omitted old source: %v", err)
	}
	reader.contents[0].Body.Content = `{"text":"又修改了范围"}`
	if err = check(); err == nil {
		t.Fatal("frozen coordinate bypassed exact source-version freshness")
	}
}

type todoRevisionAttestedRun struct{ abeeTodoPreflightRun }

func (r todoRevisionAttestedRun) AuthorizeSourceRevisionWindow(context.Context, repo.AbeeTodoRun, repo.AbeeTodoItem, time.Time, time.Time) (bool, error) {
	return true, nil
}
func TestTodoRevisionDispatchRetainsCampaignAndFullBuffer(t *testing.T) {
	campaignStart, campaignOldEnd := todoEvidenceWindow()
	m := todoEvidenceMessage("om_edit", "我来整理菜单说明")
	m.UpdateTime = timeStringMillis(campaignOldEnd.Add(time.Minute))
	m.MessagePosition = "42"
	start, end := campaignOldEnd.Add(time.Minute), campaignOldEnd.Add(time.Minute+time.Second)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}}, contents: []larkopenapi.ChatMessage{m}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: campaignStart.Add(-time.Hour)}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	clock := func() time.Time { return end.Add(time.Hour) }
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, member, AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "revision", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, IndexedMessageIDs: []string{m.MessageID}, RetrySourceIDs: []string{m.MessageID}, RetryAttempt: 5, MembershipMaxAge: time.Hour, ResourceFailures: abeeTodoReadOnlyResourceFailures{}}, clock)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := e.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{ID: "item", RunID: "revision-run", Environment: "test", AppID: "abee-dev", ChatID: group.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "revision", SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, Status: "PRECHECKING", RecognizedAt: reviewed, CreateAfter: reviewed.Add(10 * time.Minute), CreateToken: "same-token", AssigneeOpenID: "ou_sender", Summary: "整理菜单说明", DueDate: reviewed.In(abeeDailyZone).Format(time.DateOnly)}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: item.RunKind, DebugRunID: item.DebugRunID, WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted, ResourcePartition: abeeTodoResourcePartitionJSON(e)}
	for _, mode := range []string{"valid", "unattested", "short_buffer", "outside_campaign"} {
		t.Run(mode, func(t *testing.T) {
			claimed := item
			if mode == "short_buffer" {
				claimed.CreateAfter = claimed.RecognizedAt.Add(9 * time.Minute)
			}
			store := &abeeTodoTaskTickStoreFake{abeeTodoCreateStoreFake: abeeTodoCreateStoreFake{item: claimed, promote: true}, due: []repo.AbeeTodoItem{claimed}}
			sender := &abeeTodoTaskTickSenderFake{}
			input := AbeeTodoTaskTickInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "revision", AllowedChatIDs: []string{"oc_group"}, CreateEnabled: true, CleanupEnabled: true, DebugRolling: true, DebugWindowStart: campaignStart, DebugWindowEnd: campaignOldEnd.Add(2 * time.Hour), DebugWindowSize: 10 * time.Minute, DebugCreateDelay: 10 * time.Minute, AppLinkHost: "applink.larksuite.com", LeaseSeconds: 120}
			if mode == "outside_campaign" {
				input.DebugWindowStart = start.Add(time.Second)
			}
			_, err := RunAbeeTodoTaskTick(context.Background(), store, sender, func(ctx context.Context, it repo.AbeeTodoItem) (AbeeTodoEvidence, error) {
				ev, err := RequireAbeeTodoCreationEvidence(ctx, it, todoRevisionAttestedRun{abeeTodoPreflightRun{run}}, member, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, "contract", clock, time.Hour)
				if err == nil && !ev.pendingSourceRecovery {
					t.Fatal("submitted source revision lacks backend attestation")
				}
				if mode == "unattested" {
					ev.pendingSourceRecovery = false
				}
				return ev, err
			}, input)
			if mode == "valid" {
				if err != nil || sender.created != 1 {
					t.Fatalf("fresh source revision blocked by ordinary cadence gate: created=%d err=%v", sender.created, err)
				}
			} else if err == nil || sender.created != 0 || store.item.Status != "PRECHECK_BLOCKED" {
				t.Fatalf("recovery bypassed %s guard: created=%d status=%s err=%v", mode, sender.created, store.item.Status, err)
			}
		})
	}
}
