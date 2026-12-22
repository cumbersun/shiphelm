package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAbeeTodoApprovedReferenceFollowupKeepsUnverifiedLinkWithoutObject(t *testing.T) {
	ref := "https://gate-codriver.gatexsecurity.com/project-space/requirements/fbc4270e-4735-49e3-a90e-d11812a544bb?spaceId=e5cb0368-085e-45ea-8f34-6d715e26da8a"
	text := ref + " 发布时间有变动需要确认下"
	ev := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "确认发布时间的变动", AssigneeKind: "absent", ObjectReference: ref, EvidenceQuote: text}}}
	verify := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: ref, Status: "not_found"}}}, nil
	})
	accepted, e := verifyAbeeTodoObjectsWithFollowups(context.Background(), verify, ev, review, time.Now, map[string][]string{"om_one": {ref}})
	if e != nil || len(accepted.Accepted) != 1 {
		t.Fatalf("approved followup missing: accepted=%d err=%v", len(accepted.Accepted), e)
	}
	plan, e := PlanAbeeTodoReviewedRun(ev, accepted, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
	if e != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, e)
	}
	i := plan[0].Item
	if i.ObjectID != "" || i.ObjectType != "" || i.ObjectReference != "" || i.ObjectVerifiedAt != nil || !strings.Contains(i.Description, ref) || !strings.Contains(i.Description, "未核实") {
		t.Fatalf("must retain only unverified link: %+v", i)
	}

	tampered := accepted
	copied := accepted.referenceFollowups["c1"]
	copied.Version = "other-version"
	tampered.referenceFollowups = map[string]abeeTodoReferenceFollowup{"c1": copied}
	if _, err := PlanAbeeTodoReviewedRun(ev, tampered, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"}); err == nil {
		t.Fatal("follow-up approval survived changed source version")
	}
	bound := ev
	bound.GroupScope = "auto_requirement"
	if approvedAbeeTodoReferenceFollowup(bound, "om_one", ref, map[string][]string{"om_one": {ref}}) {
		t.Fatal("follow-up escaped ordinary group scope")
	}
	for _, approvals := range []map[string][]string{{"om_other": {ref}}, {"om_one": {ref + "changed"}}} {
		r, e := verifyAbeeTodoObjectsWithFollowups(context.Background(), verify, ev, review, time.Now, approvals)
		if e != nil || len(r.Accepted) != 0 {
			t.Fatalf("approval scope escaped: %+v %v", r, e)
		}
	}
	for _, status := range []string{"permission_denied", "tool_error", "ambiguous"} {
		v := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
			return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: ref, Status: status}}}, nil
		})
		r, e := verifyAbeeTodoObjectsWithFollowups(context.Background(), v, ev, review, time.Now, map[string][]string{"om_one": {ref}})
		if e == nil && len(r.Accepted) > 0 {
			t.Fatalf("approval bypassed %s", status)
		}
	}
}

func TestAbeeTodoReferenceFollowupRequiresControlledTestScope(t *testing.T) {
	for _, in := range []AbeeTodoAgentRunInput{{Environment: "prod", RunKind: "daily"}, {Environment: "test", RunKind: "daily"}, {Environment: "test", RunKind: "debug"}, {Environment: "test", RunKind: "debug", DebugRunID: "qc", SourceEditMessageID: "om_one"}} {
		in.ReferenceFollowups = map[string][]string{"om_one": {"https://example.com/ref"}}
		_, _, err := RunAbeeTodoReviewedWindow(context.Background(), nil, nil, nil, nil, nil, AbeeTodoEvidence{}, in, time.Now)
		if err == nil || !strings.Contains(err.Error(), "explicit controlled test run") {
			t.Fatalf("invalid follow-up scope: %v", err)
		}
	}
}

func TestAbeeTodoUnverifiableSourceLinkDefaultsToFollowup(t *testing.T) {
	ref := "https://gate-codriver.gatexsecurity.com/project-space/requirements/fbc4270e-4735-49e3-a90e-d11812a544bb"
	text := "请把这个需求处理下 " + ref
	ev := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "处理这个需求", AssigneeKind: "absent", ObjectReference: ref, EvidenceQuote: text}}}
	for _, status := range []string{"not_found", "permission_denied", "tool_error", "ambiguous", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			v := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
				if status == "unavailable" {
					return AbeeDailyVerifyResult{}, errors.New("service unavailable")
				}
				return AbeeDailyVerifyResult{Results: []AbeeDailyVerification{{SourceMessageID: "om_one", Reference: ref, Status: status}}}, nil
			})
			got, err := verifyAbeeTodoObjects(context.Background(), v, ev, review, time.Now)
			if err != nil || len(got.Accepted) != 1 {
				t.Fatalf("literal link followup lost: %v %+v", err, got)
			}
			plan, err := PlanAbeeTodoReviewedRun(ev, got, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
			if err != nil || len(plan) != 1 {
				t.Fatalf("plan failed: %v %+v", err, plan)
			}
			item := plan[0].Item
			if item.ObjectID != "" || item.ObjectType != "" || item.ObjectReference != "" || item.ObjectVerifiedAt != nil || !strings.Contains(item.Description, text) || !strings.Contains(item.Description, "未核实") {
				t.Fatalf("followup must preserve quote without verified association: %+v", item)
			}
		})
	}
}

func TestAbeeTodoFollowupRequiresLiteralURLAndLiveContext(t *testing.T) {
	ref := "https://gate-codriver.gatexsecurity.com/project-space/requirements/fbc4270e-4735-49e3-a90e-d11812a544bb"
	ev := todoPlanEvidence(t, "请处理这个需求")
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", ObjectReference: ref}}}
	v := abeeTodoObjectVerifierFunc(func(context.Context, AbeeDailyVerifyInput) (AbeeDailyVerifyResult, error) {
		return AbeeDailyVerifyResult{}, errors.New("unavailable")
	})
	if _, err := verifyAbeeTodoObjects(context.Background(), v, ev, r, time.Now); err == nil {
		t.Fatal("invented link survived unavailable lookup")
	}
	ev = todoPlanEvidence(t, "请处理这个需求 "+ref)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := verifyAbeeTodoObjects(ctx, v, ev, r, time.Now); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run persisted fallback: %v", err)
	}
	for _, link := range []string{"javascript:alert(1)", "https://user:password@example.com/a"} {
		if sourceAbeeTodoReferenceURL(ev, "om_one", link) {
			t.Fatal("invalid reference accepted")
		}
	}
	ev.GroupScope = "auto_requirement"
	if !sourceAbeeTodoReferenceURL(ev, "om_one", ref) {
		t.Fatal("explicit source link lost in bound group")
	}
}
