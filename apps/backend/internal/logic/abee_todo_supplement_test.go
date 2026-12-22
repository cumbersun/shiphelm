package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

func TestTodoSameWindowSupplementRetainsInstructionInOriginalPlan(t *testing.T) {
	start, end := todoEvidenceWindow()
	main := todoEvidenceMessage("om_meeting", "我负责约一场复盘会议")
	detail := todoEvidenceMessage("om_detail", "刚才那场复盘会议参会人补上@_user_1")
	detail.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_guest","name":"Jory"}`)}
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{main, detail}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	supplements := []map[string]string{{"source_handle": "om_detail", "quote": "刚才那场复盘会议参会人补上@_user_1"}}
	proposal := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_meeting", "status": "candidate"}, {"source_handle": "om_detail", "status": "none"}}, "candidates": []map[string]any{{"candidate_handle": "c1", "source_handle": "om_meeting", "evidence_quote": "我负责约一场复盘会议", "action": "约一场复盘会议", "decision": "create", "assignee_kind": "absent", "supplements": supplements}}}
	raw, _ := json.Marshal(proposal)
	ex, err := ValidateAbeeTodoExtraction(ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	audit := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_meeting", "status": "checked"}, {"source_handle": "om_detail", "status": "checked"}}, "verdicts": []map[string]any{{"candidate_handle": "c1", "decision": "accept", "evidence_quote": "我负责约一场复盘会议", "reason": "同一场会议的参会人补充属于原事项", "supplements": supplements}}}
	raw, _ = json.Marshal(audit)
	review, err := ValidateAbeeTodoReview(ev, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	review.ResultDigest = strings.Repeat("a", 64)
	review.RecognizedAt = end.Add(time.Minute)
	plan, err := PlanAbeeTodoReviewedRun(ev, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	if !strings.Contains(plan[0].Item.Description, "参会人补上@Jory") || strings.Contains(plan[0].Item.Description, "@_user_") || plan[0].Item.SourceMessageID != "om_meeting" {
		t.Fatalf("supplement lost or created separately: %+v", plan)
	}
	if len(plan[0].SupplementSourceIDs) != 1 || plan[0].SupplementSourceIDs[0] != "om_detail" {
		t.Fatal("reviewed dependency omitted from durable plan")
	}
	t.Run("independent review cannot omit supplementary evidence", func(t *testing.T) {
		delete(audit["verdicts"].([]map[string]any)[0], "supplements")
		raw, _ := json.Marshal(audit)
		if _, err := ValidateAbeeTodoReview(ev, ex, raw); err == nil {
			t.Fatal("unreviewed supplementary instruction accepted")
		}
	})
}

func TestTodoSupplementRejectsUntrustedSourceAndReviewBypass(t *testing.T) {
	start, end := todoEvidenceWindow()
	main := todoEvidenceMessage("om_meeting", "我负责约一场复盘会议")
	detail := todoEvidenceMessage("om_detail", "参会人补上Jory")
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{main, detail}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	base := AbeeTodoExtractCandidate{CandidateHandle: "c1", SourceHandle: "om_meeting", EvidenceQuote: "我负责约一场复盘会议", Action: "约复盘会议", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: main.Sender.ID, Supplements: []AbeeTodoSupplement{{SourceHandle: "om_detail", Quote: "参会人补上Jory"}}}
	for _, tc := range []struct {
		name   string
		change func(*AbeeTodoEvidence, *AbeeTodoExtractCandidate)
	}{
		{"invented quote", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) { c.Supplements[0].Quote = "改成周五" }},
		{"unknown source", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) { c.Supplements[0].SourceHandle = "om_unknown" }},
		{"self source", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) { c.Supplements[0].SourceHandle = "om_meeting" }},
		{"unrelated author", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			for i := range e.Sources {
				if e.Sources[i].Handle == "om_detail" {
					e.Sources[i].SenderOpenID = "ou_other"
				}
			}
		}},
		{"foreign chat", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			for i := range e.Sources {
				if e.Sources[i].Handle == "om_detail" {
					e.Sources[i].FromOtherChat = true
				}
			}
		}},
		{"forwarded child", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			for i := range e.Sources {
				if e.Sources[i].Handle == "om_detail" {
					e.Sources[i].UpperMessageID = "om_forward"
				}
			}
		}},
		{"unavailable", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			e.UnavailableSources = map[string]string{"om_detail": "RESOURCE_UNAVAILABLE"}
		}},
		{"retry background", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			e.ReadOnlySourceHandles = []string{"om_detail"}
		}},
		{"duplicate evidence", func(e *AbeeTodoEvidence, c *AbeeTodoExtractCandidate) {
			c.Supplements = append(c.Supplements, c.Supplements[0])
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := ev
			e.Sources = append([]AbeeTodoEvidenceSource(nil), ev.Sources...)
			c := base
			c.Supplements = append([]AbeeTodoSupplement(nil), base.Supplements...)
			tc.change(&e, &c)
			if err := validateAbeeTodoSupplements(e, c); err == nil {
				t.Fatal("unsafe supplementary source accepted")
			}
		})
	}
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: end.Add(time.Minute), Accepted: []AbeeTodoExtractCandidate{base}}
	if _, err := PlanAbeeTodoReviewedRun(ev, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("plan bypassed independent supplement review")
	}
}
