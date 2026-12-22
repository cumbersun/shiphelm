package logic

import (
	"context"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type todoBotIdentityFake struct {
	id  string
	err error
}

func (f todoBotIdentityFake) CurrentBotOpenID(context.Context) (string, error) { return f.id, f.err }

func TestTodoKnownBotOwnerCannotBeAcceptedOrDroppedIntoDefaultAuthor(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_query", "@_user_1 帮我统计一下任务；@_user_2 明天整理回归记录")
	m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_bot","name":"Abee"}`), json.RawMessage(`{"key":"@_user_2","id":"ou_human","name":"Sally"}`)}
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	e, err = bindAbeeTodoBotIdentity(t.Context(), todoBotIdentityFake{id: "ou_bot"}, e)
	if err != nil {
		t.Fatal(err)
	}
	if e.mentions["om_query"]["@_user_1"] != "ou_bot" {
		t.Fatal("bot mention removed from original evidence")
	}
	if _, err := abeeTodoCandidateOwners(e, AbeeTodoExtractCandidate{SourceHandle: "om_query", AssigneeRef: "@_user_1"}); err == nil {
		t.Fatal("bot was accepted as owner")
	}
	if ids, err := abeeTodoCandidateOwners(e, AbeeTodoExtractCandidate{SourceHandle: "om_query", AssigneeRef: "@_user_2"}); err != nil || len(ids) != 1 || ids[0] != "ou_human" {
		t.Fatalf("independent human blocked: %v %v", ids, err)
	}
	if _, err := abeeTodoCandidateOwners(e, AbeeTodoExtractCandidate{SourceHandle: "om_query", AssigneeRefs: []string{"@_user_1", "@_user_2"}}); err == nil {
		t.Fatal("mixed owners silently reduced to human")
	}
}

func TestTodoBotIdentityFailureAndAuthorFallback(t *testing.T) {
	e := todoPlanEvidence(t, "@_user_1 统计任务；我来写复盘")
	e.BotOpenID = "ou_bot"
	e.mentions["om_one"] = map[string]string{"@_user_1": "ou_bot"}
	c := AbeeTodoExtractCandidate{SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", AssigneeKind: "absent"}
	if validateAbeeTodoBotDefaultOwner(e, c) == nil {
		t.Fatal("bot request defaulted to author")
	}
	c.ContextIndependenceQuote = "@_user_1 统计任务"
	if validateAbeeTodoBotDefaultOwner(e, c) == nil {
		t.Fatal("bot quote treated as independent author commitment")
	}
	c.ContextIndependenceQuote = "我来写复盘"
	if err := validateAbeeTodoBotDefaultOwner(e, c); err != nil {
		t.Fatal(err)
	}
	if err := requireAbeeTodoNonBotOwners(t.Context(), todoBotIdentityFake{id: "ou_bot"}, []string{"ou_sender", "ou_bot"}); err == nil {
		t.Fatal("write gate accepted bot in shared owners")
	}
	if err := requireAbeeTodoNonBotOwners(t.Context(), todoBotIdentityFake{}, []string{"ou_sender"}); err == nil {
		t.Fatal("missing identity treated as human proof")
	}
	if _, err := bindAbeeTodoBotIdentity(t.Context(), todoBotIdentityFake{}, e); err == nil {
		t.Fatal("identity lookup failure silently ignored")
	}
}
