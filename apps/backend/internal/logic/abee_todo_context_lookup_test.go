package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestTodoMissingTaskContextDoesNotClearIndependentSameSourceAction(t *testing.T) {
	e := todoPlanEvidence(t, "我来整理风险表；之前那场会议补线上")
	e.isolationEnabled = true
	x := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate","context_lookup":"required"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我来整理风险表","action":"整理风险表","decision":"create","assignee_kind":"absent"}]}`
	r := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked","context_lookup":"required"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来整理风险表","reason":"独立的新交付明确；会议补充另需原任务"}]}`
	got, err := RunAbeeTodoAgents(context.Background(), &todoReviewSequence{replies: []string{x}}, &todoReviewSequence{replies: []string{r}}, e)
	if err != nil || !got.Ready || len(got.Accepted) != 1 || got.PendingSources["om_one"] != "TASK_CONTEXT_LOOKUP_REQUIRED" {
		t.Fatalf("independent action blocked or missing context not durable: ready=%v accepted=%d pending=%v error=%v", got.Ready, len(got.Accepted), got.PendingSources, err)
	}
}

func TestTodoContextLookupIsOneReadThenBusinessHold(t *testing.T) {
	for _, tc := range []struct {
		name, lookup    string
		complete, valid bool
	}{
		{"initial lookup", "required", false, true},
		{"read completed but ambiguous", "unresolved", true, true},
		{"cannot loop lookup", "required", true, false},
		{"cannot claim unread lookup complete", "unresolved", false, false},
		{"unknown lookup code", "guess", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := todoPlanEvidence(t, "刚才那场会议地点补线上")
			e.isolationEnabled = true
			if tc.complete {
				if err := json.Unmarshal([]byte(`{"task_context_lookup_complete":true}`), &e); err != nil {
					t.Fatal(err)
				}
			}
			x := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none","context_lookup":"` + tc.lookup + `"}],"candidates":[]}`
			r := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked","context_lookup":"` + tc.lookup + `"}],"verdicts":[]}`
			got, err := RunAbeeTodoAgents(context.Background(), &todoReviewSequence{replies: []string{x, x}}, &todoReviewSequence{replies: []string{r, r}}, e)
			if tc.valid {
				want := "TASK_CONTEXT_LOOKUP_REQUIRED"
				if tc.complete {
					want = "AWAITING_CLARIFICATION"
				}
				if err != nil || got.Ready || got.PendingSources["om_one"] != want {
					t.Fatalf("got ready=%v pending=%v err=%v want=%s", got.Ready, got.PendingSources, err, want)
				}
			} else if err == nil && (!strings.Contains(got.PendingSources["om_one"], "CONTRACT_INVALID")) {
				t.Fatalf("invalid lookup accepted: %+v", got)
			}
		})
	}
}

func TestTodoCompletedLookupCannotDisappearOrCreateReplacement(t *testing.T) {
	for _, mode := range []string{"no_match", "replacement"} {
		t.Run(mode, func(t *testing.T) {
			e := todoPlanEvidence(t, "刚才会议补线上")
			e.isolationEnabled = true
			e.TaskContextLookupComplete = true
			x := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"none"}],"candidates":[]}`
			r := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[]}`
			if mode == "replacement" {
				x = `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"刚才会议补线上","action":"补线上","decision":"create","assignee_kind":"absent"}]}`
			}
			got, err := RunAbeeTodoAgents(context.Background(), &todoReviewSequence{replies: []string{x, x}}, &todoReviewSequence{replies: []string{r, r}}, e)
			if mode == "no_match" {
				if err != nil || got.Ready || got.PendingSources["om_one"] != "AWAITING_CLARIFICATION" {
					t.Fatalf("lookup silently discarded: %+v %v", got, err)
				}
			} else if err == nil && len(got.Accepted) > 0 {
				t.Fatal("lookup created replacement", got)
			}
		})
	}
}
