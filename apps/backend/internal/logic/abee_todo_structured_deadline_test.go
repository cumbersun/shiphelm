package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Check the public extraction -> independent review -> submission boundary.
func TestTodoStructuredDeadlineContract(t *testing.T) {
	for _, tc := range []struct {
		name, text, due, status, date, at, zone, want string
		invalid                                       bool
	}{
		{name: "tracking label", text: "【1028-1148】我来整理检查点", status: "none", want: "2026-10-20"},
		{name: "background date", text: "2026年11月是历史版本，我来整理检查点", status: "none", want: "2026-10-20"},
		{name: "day boundary", text: "我来整理检查点，后天前交付", due: "后天前", status: "resolved", date: "2026-10-21", zone: "Asia/Taipei", want: "2026-10-21"},
		{name: "numeric clock", text: "我来整理检查点，明天下午15:30前交付", due: "明天下午15:30前", status: "resolved", date: "2026-10-20", at: "2026-10-20T15:30:00+08:00", zone: "Asia/Taipei", want: "2026-10-20"},
		{name: "invalid calendar", text: "我来整理检查点，明天交付", due: "明天", status: "resolved", date: "2026-02-30", zone: "Asia/Taipei", invalid: true},
		{name: "timestamp date mismatch", text: "我来整理检查点，明天下午15:30前交付", due: "明天下午15:30前", status: "resolved", date: "2026-10-20", at: "2026-10-21T15:30:00+08:00", zone: "Asia/Taipei", invalid: true},
		{name: "timestamp offset mismatch", text: "我来整理检查点，明天下午15:30前交付", due: "明天下午15:30前", status: "resolved", date: "2026-10-20", at: "2026-10-20T15:30:00Z", zone: "Asia/Taipei", invalid: true},
		{name: "missing timezone", text: "我来整理检查点，明天交付", due: "明天", status: "resolved", date: "2026-10-20", invalid: true},
		{name: "none cannot carry deadline", text: "我来整理检查点，明天交付", due: "明天", status: "none", date: "2026-10-20", invalid: true},
		{name: "ambiguous cannot create", text: "我来整理检查点，月底左右交付", due: "月底左右", status: "ambiguous", invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := todoPlanEvidence(t, tc.text)
			deadline := map[string]string{"status": tc.status, "quote": tc.text}
			if tc.date != "" {
				deadline["date"] = tc.date
			}
			if tc.at != "" {
				deadline["at"] = tc.at
			}
			if tc.zone != "" {
				deadline["timezone"] = tc.zone
			}
			c := map[string]any{"candidate_handle": "c1", "source_handle": "om_one", "evidence_quote": tc.text, "action": "整理检查点", "decision": "create", "assignee_kind": "absent", "deadline": deadline}
			if tc.due != "" {
				c["due_text"] = tc.due
			}
			raw, _ := json.Marshal(map[string]any{"schema_version": "2", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
			ex, err := ValidateAbeeTodoExtraction(ev, raw)
			if tc.invalid {
				if err == nil {
					t.Fatal("invalid deadline accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			v := map[string]any{"candidate_handle": "c1", "decision": "accept", "evidence_quote": tc.text, "reason": "独立核对当前行动期限与来源时间", "deadline": deadline}
			reviewRaw := func() []byte {
				b, _ := json.Marshal(map[string]any{"schema_version": "2", "coverage": []map[string]string{{"source_handle": "om_one", "status": "checked"}}, "verdicts": []any{v}})
				return b
			}
			rv, err := ValidateAbeeTodoReview(ev, ex, reviewRaw())
			if err != nil {
				t.Fatal(err)
			}
			rv.ResultDigest = strings.Repeat("a", 64)
			rv.RecognizedAt = time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)
			plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if err != nil || len(plan) != 1 || plan[0].Item.DueDate != tc.want {
				t.Fatalf("plan=%+v err=%v", plan, err)
			}
			if tc.at != "" && (plan[0].Item.DueAt == nil || plan[0].Item.DueAt.Format(time.RFC3339) != tc.at) {
				t.Fatalf("exact clock lost: %+v", plan[0].Item)
			}
			delete(v, "deadline")
			if _, err := ValidateAbeeTodoReview(ev, ex, reviewRaw()); err == nil {
				t.Fatal("missing independent deadline accepted")
			}
			different := map[string]string{"status": "ambiguous", "quote": tc.text}
			v["deadline"] = different
			if _, err := ValidateAbeeTodoReview(ev, ex, reviewRaw()); err == nil {
				t.Fatal("disagreement accepted")
			}
			delete(c, "deadline")
			raw, _ = json.Marshal(map[string]any{"schema_version": "2", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
			if _, err := ValidateAbeeTodoExtraction(ev, raw); err == nil {
				t.Fatal("missing deadline declaration accepted")
			}
		})
	}
}

func TestTodoIndependentDeadlineScopeOnlyDiffersByGroundedBoundaryPunctuation(t *testing.T) {
	text := "我今天15点交核对表。别人今天16点发布。"
	quote := "我今天15点交核对表"
	e := todoPlanEvidence(t, text)
	d := map[string]string{"status": "resolved", "quote": quote, "date": "2026-10-19", "at": "2026-10-19T15:00:00+08:00", "timezone": "Asia/Taipei"}
	c := map[string]any{"candidate_handle": "c1", "source_handle": "om_one", "evidence_quote": quote + "。", "action": "交核对表", "decision": "create", "assignee_kind": "absent", "due_text": "今天15点", "deadline": d, "deadline_scope_quote": quote}
	b, _ := json.Marshal(map[string]any{"schema_version": "2", "coverage": []map[string]string{{"source_handle": "om_one", "status": "candidate"}}, "candidates": []any{c}})
	x, err := ValidateAbeeTodoExtraction(e, b)
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]any{"candidate_handle": "c1", "decision": "accept", "evidence_quote": quote + "。", "reason": "独立核实当前行动与期限", "deadline": d, "deadline_scope_quote": quote + "。"}
	review := func() []byte {
		r, _ := json.Marshal(map[string]any{"schema_version": "2", "coverage": []map[string]string{{"source_handle": "om_one", "status": "checked"}}, "verdicts": []any{v}})
		return r
	}
	r, err := ValidateAbeeTodoReview(e, x, review())
	if err != nil || len(r.Accepted) != 1 || r.Accepted[0].DeadlineScopeQuote != quote {
		t.Fatalf("grounded sentence terminator changed audited meaning or frozen quote: %v", err)
	}
	v["deadline_scope_quote"] = "别人今天16点发布。"
	if _, err := ValidateAbeeTodoReview(e, x, review()); err == nil {
		t.Fatal("different action accepted as equivalent scope")
	}
	v["deadline_scope_quote"] = quote + "；"
	if _, err := ValidateAbeeTodoReview(e, x, review()); err == nil {
		t.Fatal("ungrounded punctuation accepted")
	}
}
