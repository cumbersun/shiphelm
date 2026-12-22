package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoPreflightRun struct{ run repo.AbeeTodoRun }

func (f abeeTodoPreflightRun) Load(_ context.Context, _, _, _ string) (repo.AbeeTodoRun, error) {
	return f.run, nil
}

func TestAbeeTodoCreationPreflightRechecksReviewedWindow(t *testing.T) {
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理登录问题")
	clock := func() time.Time { return end.Add(time.Hour) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour),
	}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats:     []larkopenapi.ChatSummary{{ChatID: "oc_group"}},
		chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, group)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := evidence.Digest()
	if err != nil {
		t.Fatal(err)
	}
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{RunID: "run-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_group",
		MembershipGeneration: 3, RunKind: "daily", SourceMessageID: message.MessageID,
		SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "PRECHECKING"}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID,
		ChatID: item.ChatID, MembershipGeneration: 3, RunKind: "daily",
		WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract",
		ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted}
	index := &abeeTodoThreadIndexFake{ready: true}
	check := func() error {
		_, err := RequireAbeeTodoCreationEvidence(ctx, item, abeeTodoPreflightRun{run}, membership,
			abeeTodoBindingFake{scope: "unbound"}, reader, index, nil, "contract", clock, 5*time.Minute)
		return err
	}
	if err := check(); err != nil {
		t.Fatalf("unchanged reviewed evidence rejected: %v", err)
	}
	if index.marked || len(index.remembered) != 0 {
		t.Fatal("execution preflight changed thread coverage")
	}
	reader.chatItems[0].Body.Content = `{"text":"取消登录问题"}`
	if err := check(); err == nil {
		t.Fatal("changed window was accepted for remote creation")
	}
	reader.chatItems[0] = message
	reader.contents[0].Deleted = true
	if err := check(); err == nil {
		t.Fatal("recalled source was accepted for remote creation")
	}
	reader.contents[0] = message
	index.ready = false
	if err := check(); err == nil {
		t.Fatal("lost old-thread coverage was accepted")
	}
	index.ready = true
	run.ContractDigest = "new-contract"
	if err := check(); err == nil {
		t.Fatal("changed expert contract was accepted")
	}
	run.ContractDigest = "contract"
	item.SourceVersion = "unexpected-version"
	if err := check(); err == nil {
		t.Fatal("item with mismatched source version was accepted")
	}
	item.SourceVersion = evidence.Sources[0].Version
	membership.status.Generation = 4
	if err := check(); err == nil {
		t.Fatal("rejoined bot was allowed to use old group evidence")
	}
}

func TestAbeeTodoEditedSourceRemainsVerifiableForDoneWithoutOldWindowScan(t *testing.T) {
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_edited", "我明天提交移动端回归记录，Web不纳入")
	message.CreateTime = timeStringMillis(start.Add(-24 * time.Hour))
	message.UpdateTime = timeStringMillis(start.Add(time.Minute))
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	evidence, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: group.ChatID, WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, group)
	if e != nil {
		t.Fatal(e)
	}
	digest, _ := evidence.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{ID: "item", RunID: "edit-run", Environment: "test", AppID: "abee-dev", ChatID: group.ChatID, MembershipGeneration: 3, RunKind: "daily", SourceMessageID: message.MessageID, SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "CREATED", TaskGUID: "original-guid"}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: "daily", SourceEditMessageID: message.MessageID, WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-48 * time.Hour)}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: group.ChatID}}}, contents: []larkopenapi.ChatMessage{message}}
	check := func() error {
		_, e := requireAbeeTodoReviewedEvidence(ctx, item, abeeTodoPreflightRun{run}, membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: false}, nil, "contract", func() time.Time { return end.Add(time.Hour) }, time.Minute, true)
		return e
	}
	if e := check(); e != nil {
		t.Fatalf("confirmed same-item edit broke subsequent Done evidence: %v", e)
	}
	if reader.chatReads != 0 {
		t.Fatal("edited single-source run scanned unrelated old-window messages")
	}
	reader.contents[0].Body.Content = `{"text":"又一次修改"}`
	if e := check(); e == nil {
		t.Fatal("newer source version authorized stale Done")
	}
	reader.contents[0] = message
	run.SourceEditMessageID = "om_other"
	if e := check(); e == nil {
		t.Fatal("wrong edit source authorized Done")
	}
	run.SourceEditMessageID = message.MessageID
	item.Status = "PRECHECKING"
	item.TaskGUID = ""
	if _, e := RequireAbeeTodoCreationEvidence(ctx, item, abeeTodoPreflightRun{run}, membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, "contract", func() time.Time { return end.Add(time.Hour) }, time.Minute); e == nil {
		t.Fatal("source edit run could create another Task")
	}
}

func TestAbeeTodoCreationPreflightUnrelatedRecallDoesNotInvalidateHealthyItem(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_healthy", "我明天整理会议记录")
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{message}}, contents: []larkopenapi.ChatMessage{message}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	clock := func() time.Time { return end.Add(time.Hour) }
	evidence, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: time.Minute, ResourceFailures: abeeTodoReadOnlyResourceFailures{}}, clock)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := evidence.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{RunID: "run", Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "daily", SourceMessageID: message.MessageID, SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "PRECHECKING"}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: "daily", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted, ResourcePartition: abeeTodoResourcePartitionJSON(evidence)}
	tombstone := todoEvidenceMessage("om_unrelated", "无关旧消息")
	tombstone.Deleted = true
	reader.chatItems = append(reader.chatItems, tombstone)
	check := func() error {
		_, err := RequireAbeeTodoCreationEvidence(context.Background(), item, abeeTodoPreflightRun{run}, membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, "contract", clock, time.Minute)
		return err
	}
	if err := check(); err != nil {
		t.Fatalf("new unrelated tombstone blocked healthy reviewed item: %v", err)
	}
	reader.chatItems[0].Deleted = true
	reader.contents[0].Deleted = true
	if err := check(); err == nil {
		t.Fatal("recall of reviewed actionable source must still invalidate creation")
	}
}

type pendingEditPreflightRun struct {
	abeeTodoPreflightRun
	allowed bool
}

func (f pendingEditPreflightRun) PendingSourceEditAuthorized(context.Context, repo.AbeeTodoItem) (bool, error) {
	return f.allowed, nil
}

func TestAbeeTodoPendingEditedSourceRequiresAuditAndFreshEvidence(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_edited", "我明天提交移动端回归记录")
	message.CreateTime = timeStringMillis(start.Add(-time.Hour))
	message.UpdateTime = timeStringMillis(start)
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: group.ChatID, WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{message}}, group)
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := evidence.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed
	item := repo.AbeeTodoItem{ID: "item", RunID: "edit-run", Environment: "test", AppID: "app", ChatID: group.ChatID, MembershipGeneration: 3, RunKind: "daily", SourceMessageID: message.MessageID, SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "PRECHECKING"}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID, ChatID: item.ChatID, MembershipGeneration: 3, RunKind: "daily", SourceEditMessageID: message.MessageID, WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract", ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: group.ChatID}}}, contents: []larkopenapi.ChatMessage{message}}
	loader := pendingEditPreflightRun{abeeTodoPreflightRun{run}, true}
	check := func() error {
		_, e := RequireAbeeTodoCreationEvidence(context.Background(), item, loader, membership, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{}, nil, "contract", func() time.Time { return end.Add(time.Hour) }, time.Minute)
		return e
	}
	if e := check(); e != nil {
		t.Fatal("audited pending edit rejected", e)
	}
	loader.allowed = false
	if e := check(); e == nil {
		t.Fatal("unaudited edit created Task")
	}
	loader.allowed = true
	reader.contents[0].Body.Content = `{"text":"已取消"}`
	if e := check(); e == nil {
		t.Fatal("newer source passed creation")
	}
	reader.contents[0] = message
	reader.contents[0].Deleted = true
	if e := check(); e == nil {
		t.Fatal("recalled source passed creation")
	}
}

func TestAbeeTodoContractUpgradeKeepsExplicitLegacySingleOwnerEvidence(t *testing.T) {
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "我明天处理登录问题")
	clock := func() time.Time { return end.Add(time.Hour) }
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{
		State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour),
	}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{
		chats:     []larkopenapi.ChatSummary{{ChatID: "oc_group"}},
		chatItems: []larkopenapi.ChatMessage{message},
	}, contents: []larkopenapi.ChatMessage{message}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{message},
	}, group)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := evidence.Digest()
	if err != nil {
		t.Fatal(err)
	}
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	item := repo.AbeeTodoItem{RunID: "run-one", Environment: "test", AppID: "abee-dev", ChatID: "oc_group",
		MembershipGeneration: 3, RunKind: "daily", SourceMessageID: message.MessageID,
		SourceVersion: evidence.Sources[0].Version, RecognizedAt: reviewed, Status: "PRECHECKING"}
	run := repo.AbeeTodoRun{ID: item.RunID, Environment: item.Environment, AppID: item.AppID,
		ChatID: item.ChatID, MembershipGeneration: 3, RunKind: "daily",
		WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: "contract",
		ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted}
	index := &abeeTodoThreadIndexFake{ready: true}
	check := func() error {
		_, err := RequireAbeeTodoCreationEvidence(ctx, item, abeeTodoPreflightRun{run}, membership,
			abeeTodoBindingFake{scope: "unbound"}, reader, index, nil, "contract", clock, 5*time.Minute)
		return err
	}
	if err := check(); err != nil {
		t.Fatalf("unchanged reviewed evidence rejected: %v", err)
	}
	item.AssigneeOpenID = "ou_owner"
	run.ContractDigest = strings.Repeat("a", 64)
	current := strings.Repeat("b", 64)
	verify := func(done bool, allowed ...string) error {
		_, err := requireAbeeTodoReviewedEvidence(ctx, item, abeeTodoPreflightRun{run}, membership, abeeTodoBindingFake{scope: "unbound"}, reader, index, nil, current, clock, 5*time.Minute, done, allowed...)
		return err
	}
	if verify(false) == nil {
		t.Fatal("unconfigured old contract accepted")
	}
	if err := verify(false, run.ContractDigest); err != nil {
		t.Fatalf("compatible pending single owner blocked: %v", err)
	}
	item.Status, item.TaskGUID = "CREATED", "existing-task"
	if err := verify(true, run.ContractDigest); err != nil {
		t.Fatalf("compatible existing Done blocked: %v", err)
	}
	item.AssigneeOpenIDs = []string{"ou_owner", "ou_other"}
	if verify(true, run.ContractDigest) == nil {
		t.Fatal("old single-owner contract authorized shared task")
	}
	item.AssigneeOpenIDs = nil
	reader.contents[0].Deleted = true
	if verify(true, run.ContractDigest) == nil {
		t.Fatal("compatibility bypassed source recall gate")
	}
	reader.contents[0].Deleted = false
	run.ContractDigest = "invalid"
	if verify(true, "invalid") == nil {
		t.Fatal("malformed compatible contract accepted")
	}
}
