package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoObjectLookupFailureKeepsIndependentlyReviewedWork(t *testing.T) {
	e := todoPlanEvidence(t, "REQ-4427的清单我来整理；我另约复盘会议")
	e.isolationEnabled = true
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), Accepted: []AbeeTodoExtractCandidate{
		{CandidateHandle: "linked", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", ObjectReference: "REQ-4427"},
		{CandidateHandle: "independent", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender"},
	}}
	verify := func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-4427", Status: "tool_error"}}}, nil
	}
	got, err := verifyAbeeTodoObjects(context.Background(), verify, e, r, time.Now)
	if err != nil || !got.Ready || len(got.Accepted) != 1 || got.Accepted[0].CandidateHandle != "independent" || got.PendingSources["om_one"] == "" || got.ResultDigest == r.ResultDigest {
		t.Fatalf("local object failure blocked independent work or lost retry: %+v %v", got, err)
	}
}

func TestTodoObjectFailurePersistsPendingAndCommitsHealthySameMessage(t *testing.T) {
	text := "REQ-4427的清单我来整理；我另约复盘会议"
	e := todoPlanEvidence(t, text)
	e.isolationEnabled = true
	_, end := todoEvidenceWindow()
	extract := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"linked","source_handle":"om_one","evidence_quote":"REQ-4427的清单我来整理","action":"整理清单","decision":"create","assignee_kind":"absent","object_reference":"REQ-4427"},{"candidate_handle":"independent","source_handle":"om_one","evidence_quote":"我另约复盘会议","action":"约复盘会议","decision":"create","assignee_kind":"absent"}]}`}
	review := &abeeTodoAgentFake{reply: `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"linked","decision":"accept","evidence_quote":"REQ-4427的清单我来整理","reason":"独立核实"},{"candidate_handle":"independent","decision":"accept","evidence_quote":"我另约复盘会议","reason":"另一项独立交付"}]}`}
	runs := &abeeTodoRunStoreFake{}
	items := &abeeTodoSubmitStoreFake{}
	failures := &todoFailureRecorderFake{}
	in := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: failures,
		ObjectVerifier: func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-4427", Status: "tool_error"}}}, nil
		},
	}
	got, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", text)}}}, runs, items, extract, review, e, in, func() time.Time { return end.Add(time.Minute) })
	if err != nil || got.Disposition != "submitted" || len(items.items) != 1 || items.items[0].Item.Summary != "约复盘会议" || got.ResourceFailures["om_one"] == "" {
		t.Fatalf("partial object failure did not reach independent durable exit: %+v items=%+v err=%v", got, items.items, err)
	}
}

func TestTodoObjectIsolationRevisionPreservesFrozenEvidence(t *testing.T) {
	e, in, reader, collection := todoUnavailableContextEvidence(t, "我来补文字验收清单")
	if e.ReviewIsolationVersion != 5 {
		t.Fatalf("new object isolation must use a distinct evidence revision: %d", e.ReviewIsolationVersion)
	}
	for _, version := range []int{1, 2, 3, 4, 5} {
		in.FrozenIsolationVersion = version
		got, err := collectAbeeTodoIsolatedEvidence(context.Background(), reader, in, collection.Messages, collection, map[string]string{})
		if err != nil || got.ReviewIsolationVersion != version {
			t.Fatalf("frozen version %d overwritten: %d %v", version, got.ReviewIsolationVersion, err)
		}
		if version == 5 {
			a, _ := e.Digest()
			b, _ := got.Digest()
			if a != b {
				t.Fatal("same-version execution preflight changed evidence")
			}
		}
	}
}

func TestDailyCompactCodeAliasRequiresMatchingRealObjectEvidence(t *testing.T) {
	id := "f97af345-1142-48f8-861c-c514d9b0d113"
	row := AbeeDailyVerification{SourceMessageID: "om_source", Reference: "REQ4427", ObjectType: "requirement", ObjectID: id, Status: "verified"}
	for _, name := range []string{"mcp__codriver_agent_mcp__codrive_entity_resolve", "mcp__codriver_agent_mcp__codrive_requirement_context"} {
		args := map[string]any{"query": "REQ-4427"}
		body := `{"resolution":"resolved","entity":{"entity_type":"requirement","id":"` + id + `"}}`
		if strings.HasSuffix(name, "requirement_context") {
			args = map[string]any{"requirement_id": "REQ-4427"}
			body = `{"requirement":{"id":"` + id + `","requirement_no":"REQ-4427","status":"in_progress"}}`
		}
		snapshot := []map[string]any{
			{"type": "ai", "tool_calls": []any{map[string]any{"id": "read", "name": name, "args": args}}},
			{"type": "tool", "tool_call_id": "read", "content": `{"ok":true,"status":"succeeded","result":` + body + `}`},
		}
		if got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot); got[0].Status != "verified" {
			t.Fatalf("successful exact alias lookup falsely rejected: %s %+v", name, got)
		}
		args["query"], args["requirement_id"] = "REQ-4428", "REQ-4428"
		if got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot); got[0].Status != "tool_error" {
			t.Fatalf("different numbered object accepted: %+v", got)
		}
	}
}
