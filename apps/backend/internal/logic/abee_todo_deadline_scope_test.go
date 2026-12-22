package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTodoReviewedDeadlineScopeBelongsToCurrentAction(t *testing.T) {
	for _, tc := range []struct{ text, scope, due, want, quote string }{
		{"我来验收导出功能，验完后天再发布", "我来验收导出功能", "", "2026-10-20", ""},
		{"我今天验收导出功能，后天由发布同事上线", "我今天验收导出功能", "今天", "2026-10-19", ""},
		{"我来验收导出功能，验完后天再发布", "我来验收导出功能", "", "2026-10-20", "我来验收导出功能，验完后天再发布"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			ev := todoPlanEvidence(t, tc.text)
			quote := tc.quote
			if quote == "" {
				quote = tc.scope
			}
			c := map[string]string{"candidate_handle": "c1", "source_handle": "om_one", "evidence_quote": quote, "action": "验收导出功能", "decision": "create", "assignee_kind": "absent", "due_text": tc.due, "deadline_scope_quote": tc.scope}
			raw, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
			ex, err := ValidateAbeeTodoExtraction(ev, raw)
			if err != nil {
				t.Fatal(err)
			}
			v := map[string]string{"candidate_handle": "c1", "decision": "accept", "evidence_quote": tc.scope, "reason": "验收为当前行动；后续发布期限不属于验收", "deadline_scope_quote": tc.scope}
			reviewRaw := func() []byte {
				b, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "checked"}}, "verdicts": []any{v}})
				return b
			}
			rv, err := ValidateAbeeTodoReview(ev, ex, reviewRaw())
			if err != nil {
				t.Fatal(err)
			}
			rv.ResultDigest = strings.Repeat("a", 64)
			rv.RecognizedAt = time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)
			plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if err != nil || len(plan) != 1 || plan[0].Item.DueDate != tc.want || plan[0].EvidenceQuote != quote {
				t.Fatalf("plan=%+v err=%v", plan, err)
			}
			delete(v, "deadline_scope_quote")
			if _, err := ValidateAbeeTodoReview(ev, ex, reviewRaw()); err == nil {
				t.Fatal("extractor-only scope accepted without independent review")
			}
			c["due_text"] = "后天"
			raw, _ = json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
			if _, err := ValidateAbeeTodoExtraction(ev, raw); err == nil {
				t.Fatal("another action deadline escaped its witnessed scope")
			}
		})
	}
}

func TestTodoDeadlineScopeCannotHideExecutionCondition(t *testing.T) {
	ev := todoPlanEvidence(t, "审批通过后，我来验收导出功能，后天发布")
	ex, err := ValidateAbeeTodoExtraction(ev, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我来验收导出功能","deadline_scope_quote":"我来验收导出功能","action":"验收导出功能","decision":"create","assignee_kind":"absent"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rv, err := ValidateAbeeTodoReview(ev, ex, []byte(`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来验收导出功能","deadline_scope_quote":"我来验收导出功能","reason":"测试不能隐藏全源审批限制"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	rv.ResultDigest = strings.Repeat("a", 64)
	rv.RecognizedAt = time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)
	if _, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("scope hid an unresolved approval condition")
	}
}

func TestTodoDeadlineScopeCannotBorrowAnotherSourceClause(t *testing.T) {
	ev := todoPlanEvidence(t, "我来验收导出功能；小李后天发布")
	for _, scope := range []string{"小李后天发布", "原文不存在"} {
		c := map[string]string{"candidate_handle": "c1", "source_handle": "om_one", "evidence_quote": "我来验收导出功能", "action": "验收导出功能", "decision": "create", "assignee_kind": "absent", "deadline_scope_quote": scope}
		raw, _ := json.Marshal(map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
		if _, err := ValidateAbeeTodoExtraction(ev, raw); err == nil {
			t.Fatalf("unrelated or invented deadline scope accepted: %s", scope)
		}
	}
}
