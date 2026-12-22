package logic

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestTodoFinalOutputExamplesMatchBothLiveContracts(t *testing.T) {
	e := todoPlanEvidence(t, "我来整理检查点，10月20日下午15:30前交付")
	x := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我来整理检查点","action":"整理检查点","decision":"create","assignee_kind":"absent"}]}`}}
	r := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我来整理检查点","reason":"明确承诺"}]}`}}
	if _, err := RunAbeeTodoAgents(context.Background(), x, r, e); err != nil {
		t.Fatal(err)
	}
	marker := "\nJSON结构示例（只示范结构，不是本轮来源）：\n"
	examples := []string{}
	for _, input := range []string{x.inputs[0].ModelPrompt(), r.inputs[0].ModelPrompt()} {
		i := strings.LastIndex(input, marker)
		if i < 0 {
			t.Fatal("final JSON contract has no adjacent complete example")
		}
		examples = append(examples, strings.TrimSpace(input[i+len(marker):]))
	}
	ex, err := ValidateAbeeTodoExtraction(e, []byte(examples[0]))
	if err != nil {
		t.Fatal("example extraction no longer matches actual validator:", err)
	}
	if _, err := ValidateAbeeTodoReview(e, ex, []byte(examples[1])); err != nil {
		t.Fatal("example review no longer matches actual validator:", err)
	}
}

func TestDailyToolDeliveryDoesNotBecomeTextJSON(t *testing.T) {
	f := &dailySummaryAskerFake{reply: dailySkipReply}
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	_, err := GenerateAbeeDailySummary(context.Background(), f, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if f.input.StructuredOutput || strings.Contains(f.input.ModelPrompt(), "最终响应格式：只输出") {
		t.Fatal("typed submit tool was replaced by assistant-text JSON instructions")
	}
}
