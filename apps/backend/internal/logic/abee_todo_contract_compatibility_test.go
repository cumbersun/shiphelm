package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestTodoReviewedContractCompatibilityRequiresExplicitExactDigest(t *testing.T) {
	old, current := strings.Repeat("a", 64), strings.Repeat("b", 64)
	if abeeTodoReviewedContractCompatible(old, current, nil) {
		t.Fatal("unlisted historical contract accepted")
	}
	if !abeeTodoReviewedContractCompatible(old, current, []string{old}) {
		t.Fatal("explicit reviewed predecessor blocked")
	}
	if abeeTodoReviewedContractCompatible("bad", current, []string{"bad"}) {
		t.Fatal("malformed predecessor accepted")
	}
	if abeeTodoReviewedContractCompatible(old, "bad", []string{old}) {
		t.Fatal("malformed current contract accepted")
	}
	if abeeTodoReviewedContractCompatible(old, current, []string{strings.Repeat("c", 64)}) {
		t.Fatal("wrong predecessor accepted")
	}
}

type todoCompatibleMembersReader struct{ *abeeTodoForwardReader }

func (r todoCompatibleMembersReader) ListChatMemberOpenIDs(context.Context, string) ([]string, error) {
	return []string{"ou_sender", "ou_other"}, nil
}

func TestTodoReviewedPredecessorKeepsSharedOwnersAndSourceGates(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_one", "一起整理记录")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	digest, _ := e.Digest()
	reviewed := end.Add(time.Minute)
	submitted := reviewed.Add(time.Second)
	old, current := strings.Repeat("a", 64), strings.Repeat("b", 64)
	run := repo.AbeeTodoRun{ID: "run", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "daily", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: old, ReviewDigest: "review", ReviewDisposition: "ready", ReviewedAt: reviewed, SubmittedAt: &submitted, ResourcePartition: abeeTodoResourcePartitionJSON(e)}
	item := repo.AbeeTodoItem{RunID: "run", Environment: "test", AppID: "app", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "daily", SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, RecognizedAt: reviewed, Status: "CREATED", TaskGUID: "existing", AssigneeOpenID: "ou_sender", AssigneeOpenIDs: []string{"ou_sender", "ou_other"}}
	reader := todoCompatibleMembersReader{&abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{m}}, contents: []larkopenapi.ChatMessage{m}}}
	member := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3, JoinedAt: start.Add(-time.Hour)}}
	check := func(allowed []string) error {
		_, err := requireAbeeTodoReviewedEvidenceWithContracts(t.Context(), item, abeeTodoPreflightRun{run}, member, abeeTodoBindingFake{scope: "unbound"}, reader, &abeeTodoThreadIndexFake{ready: true}, nil, current, func() time.Time { return end.Add(time.Hour) }, time.Minute, true, allowed)
		return err
	}
	if check(nil) == nil {
		t.Fatal("unconfigured shared predecessor allowed")
	}
	if err := check([]string{old}); err != nil {
		t.Fatal(err)
	}
	reader.contents[0].Body.Content = `{"text":"取消"}`
	if check([]string{old}) == nil {
		t.Fatal("compatibility bypassed changed original source")
	}
}
