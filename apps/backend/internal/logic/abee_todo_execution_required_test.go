package logic

import (
	"context"
	"strings"
	"testing"
)

func TestTodoLiveV2MissingExecutionRetriesExtractorBeforeReview(t *testing.T) {
	evidence := todoPlanEvidence(t, "我负责整理失败日志")
	bad := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我负责整理失败日志","action":"整理失败日志","decision":"create","assignee_kind":"absent","deadline":{"status":"none","quote":"我负责整理失败日志"}}]}`
	good := strings.Replace(bad, `"deadline":`, `"execution":{"status":"ready","quote":"我负责整理失败日志"},"deadline":`, 1)
	verdict := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责整理失败日志","reason":"作者明确承诺","execution":{"status":"ready","quote":"我负责整理失败日志"},"deadline":{"status":"none","quote":"我负责整理失败日志"}}]}`
	x := &todoReviewSequence{replies: []string{bad, good}}
	r := &todoReviewSequence{replies: []string{verdict}}
	got, err := RunAbeeTodoAgents(context.Background(), x, r, evidence)
	if err != nil || !got.Ready || len(got.Accepted) != 1 || x.calls != 2 || r.calls != 1 {
		t.Fatalf("extract=%d review=%d ready=%v accepted=%d err=%v", x.calls, r.calls, got.Ready, len(got.Accepted), err)
	}
	if !strings.Contains(x.inputs[1].Prompt, "execution") {
		t.Fatal("missing field correction not returned to extractor")
	}
	if _, err = ValidateAbeeTodoExtraction(evidence, []byte(bad)); err != nil {
		t.Fatalf("historical compatibility lost: %v", err)
	}
}

func TestTodoLiveV2AcceptsNestedIndependentExecutionQuotes(t *testing.T) {
	source := "【验收样本】我负责整理失败日志，明天交付"
	evidence := todoPlanEvidence(t, source)
	extraction := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我负责整理失败日志，明天交付","action":"整理失败日志","decision":"create","assignee_kind":"absent","due_text":"明天","deadline":{"status":"resolved","quote":"我负责整理失败日志，明天交付","date":"2026-05-02","timezone":"Asia/Taipei"},"execution":{"status":"ready","quote":"我负责整理失败日志，明天交付"}}]}`
	verdict := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责整理失败日志，明天交付","reason":"明确承诺","deadline":{"status":"resolved","quote":"我负责整理失败日志，明天交付","date":"2026-05-02","timezone":"Asia/Taipei"},"execution":{"status":"ready","quote":"【验收样本】我负责整理失败日志，明天交付"}}]}`
	x := &todoReviewSequence{replies: []string{extraction}}
	r := &todoReviewSequence{replies: []string{verdict}}
	got, err := RunAbeeTodoAgents(context.Background(), x, r, evidence)
	if err != nil || !got.Ready || len(got.Accepted) != 1 || r.calls != 1 {
		t.Fatalf("matched original source spans did not pass independent review: ready=%v accepted=%d calls=%d err=%v", got.Ready, len(got.Accepted), r.calls, err)
	}
}

func TestTodoIndependentExecutionRejectsDifferentActionOrState(t *testing.T) {
	candidate := &AbeeTodoExecutionParameters{Status: "ready", Quote: "我负责整理失败日志"}
	for _, verdict := range []*AbeeTodoExecutionParameters{
		nil,
		{Status: "ready", Quote: "我负责上传录屏"},
		{Status: "waiting", Quote: "我负责整理失败日志"},
	} {
		if sameAbeeTodoExecution(candidate, verdict) {
			t.Fatalf("independent review agreed to a different action or state: %+v", verdict)
		}
	}
}
