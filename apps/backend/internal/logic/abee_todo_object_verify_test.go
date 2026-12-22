package logic

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoObjectVerificationUsesSourceAuthorAndPreservesExactDeadline(t *testing.T) {
	text := "REQ-3981 的核对结果我来补进验收记录，明天中午前整理完。"
	evidence := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "把核对结果补进验收记录", AssigneeKind: "absent", DueText: "明天中午前", ObjectReference: "REQ-3981", EvidenceQuote: text}}}
	seen := false
	verifier := abeeTodoObjectVerifierFunc(func(_ context.Context, in AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		seen = true
		if in.AuthorLarkID != "ou_sender" || len(in.References) != 1 || in.References[0].Reference != "REQ-3981" || in.References[0].SourceMessageID != "om_one" {
			t.Fatalf("wrong delegated scope: %+v", in)
		}
		return AbeeDailyVerifyResult{SchemaVersion: "1", Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-3981", ObjectType: "requirement", ObjectID: "406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce", Status: "verified"}}}, nil
	})
	resolved, err := verifyAbeeTodoObjects(context.Background(), verifier, evidence, review, time.Now)
	if err != nil || !seen || resolved.ResultDigest == review.ResultDigest {
		t.Fatalf("verify err=%v seen=%v", err, seen)
	}
	plan, err := PlanAbeeTodoReviewedRun(evidence, resolved, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
	if err != nil || len(plan) != 1 || plan[0].Item.ObjectID != "406a5cfb-aef8-4c4a-9dcb-2aa8a894a1ce" || plan[0].Item.ObjectVerifiedAt == nil || !strings.Contains(plan[0].Item.Description, "REQ-3981") || plan[0].Item.DueAt == nil || plan[0].Item.DueAt.Hour() != 12 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	bound := evidence
	bound.GroupRequirement = &AbeeDailyGroupRequirement{ID: "00000000-0000-4000-8000-000000000099", No: "REQ-3981"}
	conflicted, err := verifyAbeeTodoObjects(context.Background(), verifier, bound, review, time.Now)
	if err != nil || len(conflicted.Accepted) != 0 || len(conflicted.dropped) != 1 || conflicted.dropped[0].Reason != "binding_conflict" {
		t.Fatalf("binding conflict should drop only candidate: review=%+v err=%v", conflicted, err)
	}
	forged := review
	forged.Accepted = append([]AbeeTodoExtractCandidate(nil), review.Accepted...)
	forged.Accepted[0].SourceSenderOpenID = "ou_creator"
	if _, err := verifyAbeeTodoObjects(context.Background(), verifier, evidence, forged, time.Now); err == nil {
		t.Fatal("candidate author replaced real source author")
	}
	for _, status := range []string{"not_found", "ambiguous"} {
		denied := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-3981", Status: status}}}, nil
		})
		result, err := verifyAbeeTodoObjects(context.Background(), denied, evidence, review, time.Now)
		if err != nil || len(result.Accepted) != 0 || len(result.dropped) != 1 {
			t.Fatalf("status %s should drop candidate: result=%+v err=%v", status, result, err)
		}
	}
	for _, status := range []string{"permission_denied", "tool_error"} {
		denied := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-3981", Status: status}}}, nil
		})
		if _, err := verifyAbeeTodoObjects(context.Background(), denied, evidence, review, time.Now); err == nil {
			t.Fatalf("status %s must fail closed", status)
		}
	}

	// Candidate-specific lookup failures must not discard unrelated candidates.
	mixed := review
	mixed.Accepted = append(append([]AbeeTodoExtractCandidate(nil), review.Accepted...), AbeeTodoExtractCandidate{CandidateHandle: "c2", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "把核对结果补进验收记录", AssigneeKind: "absent", DueText: "明天中午前", EvidenceQuote: text})
	count := 0
	mixedVerifier := abeeTodoObjectVerifierFunc(func(_ context.Context, _ AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		count++
		if count == 1 {
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: "REQ-3981", Status: "not_found"}}}, nil
		}
		return AbeeDailyVerifyResult{}, nil
	})
	result, err := verifyAbeeTodoObjects(context.Background(), mixedVerifier, evidence, mixed, time.Now)
	if err != nil || len(result.Accepted) != 1 || result.Accepted[0].CandidateHandle != "c2" || len(result.dropped) != 1 {
		t.Fatalf("one bad reference must not discard unrelated candidate: result=%+v err=%v", result, err)
	}
	plan, err = PlanAbeeTodoReviewedRun(evidence, result, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
	if err != nil || len(plan) != 1 || plan[0].Item.ObjectReference != "" {
		t.Fatalf("unreferenced candidate should remain eligible: plan=%+v err=%v", plan, err)
	}
}

func TestTodoObjectVerifierReceivesOriginalAuthorClaimWithLiteralLink(t *testing.T) {
	const reference = "REQ4427"
	const refURL = "https://gate-codriver-test.gatexsecurity.com/project-space/requirements/f97af345-1142-48f8-861c-c514d9b0d113?spaceId=63dcc003-61f3-4c89-8510-3a770107f07f"
	text := "REQ4427这条我补一份需求状态回显检查记录，今天18点给，不改需求本身的优先级。\n" + refURL
	evidence := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "补需求状态回显检查记录", AssigneeKind: "absent", ObjectReference: reference, EvidenceQuote: text}}}
	seen := false
	verifier := func(_ context.Context, in AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		seen = true
		if in.AuthorLarkID != "ou_sender" || len(in.Messages) != 1 || in.Messages[0].MessageID != "om_one" || in.Messages[0].Sender.ID != "ou_sender" || in.Messages[0].Body.Content != evidence.Sources[0].ContentJSON {
			t.Fatalf("object lookup lost the scoped original claim: %+v", in.Messages)
		}
		prompt, err := BuildAbeeDailyVerifyPrompt(in)
		if err != nil || !strings.Contains(prompt, "f97af345-1142-48f8-861c-c514d9b0d113") || !strings.Contains(prompt, "需求状态回显检查记录") {
			t.Fatal("object verifier cannot see the author's literal link", err)
		}
		return AbeeDailyVerifyResult{SchemaVersion: "1", Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: reference, ObjectType: "requirement", ObjectID: "f97af345-1142-48f8-861c-c514d9b0d113", Status: "verified"}}}, nil
	}
	got, err := verifyAbeeTodoObjects(context.Background(), verifier, evidence, review, time.Now)
	if err != nil || !seen || len(got.Accepted) != 1 || len(got.verifiedObjects) != 1 {
		t.Fatal("source-author object verification did not preserve the task", err)
	}
}
