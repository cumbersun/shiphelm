package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

func TestSharedTodoSourceAuthorSurvivesIndependentReviewAndPlan(t *testing.T) {
	start, end := todoEvidenceWindow()
	msg := todoEvidenceMessage("om_one", "@_user_1 咱俩一起核对，各自都完成才结束")
	msg.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_sally","name":"Sally"}`)}
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{msg}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	scope := abeeTodoOutputScope(ev, nil)
	if !strings.Contains(scope, `"shared_author_ref_by_source":{"om_one":"source_author"}`) || !strings.Contains(scope, `"allowed_mention_keys_by_source":{"om_one":["@_user_1"]}`) {
		t.Fatal("author reference missing or original mention scope changed")
	}
	raw := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"咱俩一起核对，各自都完成才结束","action":"一起核对","decision":"create","assignee_kind":"mention","assignee_refs":["source_author","@_user_1"]}]}`
	ex, err := ValidateAbeeTodoExtraction(ev, []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	review := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"咱俩一起核对，各自都完成才结束","reason":"作者与被提及者共同交付","assignee_refs":["@_user_1","source_author"]}]}`
	rv, err := ValidateAbeeTodoReview(ev, ex, []byte(review))
	if err != nil {
		t.Fatal(err)
	}
	rv.ResultDigest = strings.Repeat("a", 64)
	rv.RecognizedAt = end.Add(time.Minute)
	plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v error=%v", plan, err)
	}
	owners := plan[0].Item.OwnerIDs()
	if len(owners) != 2 || !strings.Contains(strings.Join(owners, ","), msg.Sender.ID) || !strings.Contains(strings.Join(owners, ","), "ou_sally") {
		t.Fatalf("lost author: %v", owners)
	}
	// Persisted owner serialization must retain the author without fabricating
	// a mention in the original source or changing its frozen identity.
	b, err := json.Marshal(plan[0].Item.AssigneeOpenIDs)
	if err != nil || !strings.Contains(string(b), msg.Sender.ID) || !strings.Contains(string(b), "ou_sally") || len(ev.Sources[0].Mentions) != 1 {
		t.Fatalf("owner serialization or frozen source changed: %v", err)
	}
	if _, err = ValidateAbeeTodoReview(ev, ex, []byte(strings.Replace(review, `["@_user_1","source_author"]`, `["@_user_1"]`, 1))); err == nil {
		t.Fatal("review dropped author")
	}
	for _, refs := range []string{`["source_author"]`, `["source_author","ou_sally"]`, `["source_author","source_author"]`} {
		if _, err = ValidateAbeeTodoExtraction(ev, []byte(strings.Replace(raw, `["source_author","@_user_1"]`, refs, 1))); err == nil {
			t.Fatalf("unsafe refs accepted: %s", refs)
		}
	}
	single := strings.Replace(raw, `"assignee_refs":["source_author","@_user_1"]`, `"assignee_ref":"@_user_1"`, 1)
	one, err := ValidateAbeeTodoExtraction(ev, []byte(single))
	if err != nil || one.Candidates[0].AssigneeOpenID != "ou_sally" {
		t.Fatalf("single assignment changed: %+v %v", one, err)
	}
	ev.Sources = nil
	if _, err = abeeTodoCandidateOwners(ev, ex.Candidates[0]); err == nil {
		t.Fatal("missing real source accepted")
	}
}

func TestSharedTodoAuthorReferenceRejectsUntrustedIdentity(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   AbeeTodoEvidenceSource
		mentions map[string]string
		bot      string
	}{
		{"app", AbeeTodoEvidenceSource{Handle: "s", SenderType: "app", SenderOpenID: "ou_author"}, map[string]string{"@_user_1": "ou_other"}, ""},
		{"bad-id", AbeeTodoEvidenceSource{Handle: "s", SenderOpenID: "user_author"}, map[string]string{"@_user_1": "ou_other"}, ""},
		{"bot", AbeeTodoEvidenceSource{Handle: "s", SenderOpenID: "ou_author"}, map[string]string{"@_user_1": "ou_other"}, "ou_author"},
		{"collision", AbeeTodoEvidenceSource{Handle: "s", SenderOpenID: "ou_author"}, map[string]string{"@_user_1": "ou_other", "source_author": "ou_other"}, ""},
		{"same-person", AbeeTodoEvidenceSource{Handle: "s", SenderOpenID: "ou_author"}, map[string]string{"@_user_1": "ou_author"}, ""},
		{"wrong-source", AbeeTodoEvidenceSource{Handle: "context", SenderOpenID: "ou_author"}, map[string]string{"@_user_1": "ou_other"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := AbeeTodoEvidence{Sources: []AbeeTodoEvidenceSource{tc.source}, BotOpenID: tc.bot, mentions: map[string]map[string]string{"s": tc.mentions}}
			if _, err := abeeTodoCandidateOwners(ev, AbeeTodoExtractCandidate{SourceHandle: "s", AssigneeRefs: []string{"source_author", "@_user_1"}}); err == nil {
				t.Fatal("unsafe author identity accepted")
			}
		})
	}
}
