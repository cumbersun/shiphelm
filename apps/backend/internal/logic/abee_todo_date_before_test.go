package logic

import (
	"strings"
	"testing"
	"time"
)

func TestTodoDateBeforeKeepsNamedDayAllDay(t *testing.T) {
	sent := time.Date(2026, 10, 27, 16, 28, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, want string }{{"今天前", "2026-10-27"}, {"明天前", "2026-10-28"}, {"后天前", "2026-10-29"}, {"明天之前完成", "2026-10-28"}, {"后天以前验收完成", "2026-10-29"}, {"周五前", "2026-10-30"}, {"这周五之前", "2026-10-30"}, {"下星期一前交付", "2026-11-02"}, {"2026-11-02以前", "2026-11-02"}} {
		day, at, err := abeeTodoDeadline(tc.raw, sent, []string{"这个功能验收下，" + tc.raw + "就可以。"})
		if err != nil || day != tc.want || at != nil {
			t.Errorf("%s: day=%s precise=%v err=%v", tc.raw, day, at, err)
		}
	}
	localMidnightSource := time.Date(2026, 10, 27, 16, 30, 0, 0, time.UTC)
	if day, at, err := abeeTodoDeadline("明天前", localMidnightSource, []string{"明天前提交"}); err != nil || day != "2026-10-29" || at != nil {
		t.Fatalf("source timezone was lost: %s %v %v", day, at, err)
	}
}
func TestTodoDateBeforeRetainsAmbiguityAndClockGuards(t *testing.T) {
	sent := time.Date(2026, 10, 27, 16, 28, 0, 0, abeeDailyZone)
	for _, raw := range []string{"明天前后完成", "周五前后", "明天前一天", "明天前或后天", "后天以前不做", "2026-02-30前", "明天前到周五"} {
		if day, at, err := abeeTodoDeadline(raw, sent, []string{raw}); err == nil {
			t.Errorf("ambiguous %s accepted: %s %v", raw, day, at)
		}
	}
	if _, _, err := abeeTodoDeadline("明天前", sent, []string{"明天前完成，或者后天交付"}); err == nil {
		t.Fatal("competing date was discarded")
	}
	if _, _, err := abeeTodoDeadline("周五前", sent, []string{"明天交付"}); err == nil {
		t.Fatal("ungrounded deadline was accepted")
	}
	if day, at, err := abeeTodoDeadline("明天15:30前", sent, []string{"明天15:30前交付"}); err != nil || day != "2026-10-28" || at == nil || at.Hour() != 15 || at.Minute() != 30 {
		t.Fatalf("explicit clock regressed: %s %v %v", day, at, err)
	}
}

func TestTodoDateBeforePlanPreservesDeadlineQuote(t *testing.T) {
	text := "这个功能验收下，后天前验收完成就可以"
	evidence := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: text, Action: "验收该功能", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender", DueText: "后天前"}}}
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	item := plan[0].Item
	if item.DueDate != "2026-10-21" || item.DueAt != nil || item.AssigneeOpenID != "ou_sender" || !strings.Contains(item.Description, "截止原文：后天前") || plan[0].EvidenceQuote != text {
		t.Fatalf("date/owner/quote lost: %+v", plan[0])
	}
}
